package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var ErrSpotNotFree = errors.New("车位不是空闲状态")
var ErrDuplicatePayment = errors.New("该合同本月已缴费")

type Spot struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	Type        string `json:"type"`
	MonthlyRent int    `json:"monthly_rent"`
	Status      string `json:"status"`
}

type Contract struct {
	ID             int64  `json:"id"`
	OwnerName      string `json:"owner_name"`
	Phone          string `json:"phone"`
	LicensePlate   string `json:"license_plate"`
	SpotID         int64  `json:"spot_id"`
	StartDate      string `json:"start_date"`
	DurationMonths int    `json:"duration_months"`
	EndDate        string `json:"end_date"`
	SpotNumber     string `json:"spot_number"`
}

type Payment struct {
	ID         int64  `json:"id"`
	ContractID int64  `json:"contract_id"`
	Month      string `json:"month"`
	PaidAt     string `json:"paid_at"`
}

type Stats struct {
	ExpiringThisMonth int64 `json:"expiring_this_month"`
	FreeSpots         int64 `json:"free_spots"`
}

func InitDB(db *sql.DB) error {
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return err
	}
	schema := `
	CREATE TABLE IF NOT EXISTS spots (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		number TEXT NOT NULL UNIQUE,
		type TEXT NOT NULL CHECK(type IN ('地面','地下','立体')),
		monthly_rent INTEGER NOT NULL CHECK(monthly_rent >= 0),
		status TEXT NOT NULL DEFAULT '空闲' CHECK(status IN ('空闲','租用中','维修'))
	);
	CREATE TABLE IF NOT EXISTS contracts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		owner_name TEXT NOT NULL,
		phone TEXT NOT NULL,
		license_plate TEXT NOT NULL,
		spot_id INTEGER NOT NULL,
		start_date TEXT NOT NULL,
		duration_months INTEGER NOT NULL CHECK(duration_months > 0),
		FOREIGN KEY (spot_id) REFERENCES spots(id)
	);
	CREATE TABLE IF NOT EXISTS payments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		contract_id INTEGER NOT NULL,
		month TEXT NOT NULL,
		paid_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
		FOREIGN KEY (contract_id) REFERENCES contracts(id),
		UNIQUE(contract_id, month)
	);
	`
	_, err := db.Exec(schema)
	return err
}

func CreateSpot(db *sql.DB, s *Spot) error {
	res, err := db.Exec("INSERT INTO spots (number, type, monthly_rent, status) VALUES (?, ?, ?, ?)",
		s.Number, s.Type, s.MonthlyRent, s.Status)
	if err != nil {
		return err
	}
	s.ID, _ = res.LastInsertId()
	return nil
}

func ListSpots(db *sql.DB) ([]Spot, error) {
	rows, err := db.Query("SELECT id, number, type, monthly_rent, status FROM spots ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var spots []Spot
	for rows.Next() {
		var s Spot
		if err := rows.Scan(&s.ID, &s.Number, &s.Type, &s.MonthlyRent, &s.Status); err != nil {
			return nil, err
		}
		spots = append(spots, s)
	}
	return spots, nil
}

func UpdateSpot(db *sql.DB, s *Spot) error {
	_, err := db.Exec("UPDATE spots SET number=?, type=?, monthly_rent=?, status=? WHERE id=?",
		s.Number, s.Type, s.MonthlyRent, s.Status, s.ID)
	return err
}

func CreateContract(db *sql.DB, c *Contract) error {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRow("SELECT status FROM spots WHERE id=?", c.SpotID).Scan(&status)
	if err != nil {
		return err
	}
	if status != "空闲" {
		return ErrSpotNotFree
	}

	res, err := tx.Exec(
		"INSERT INTO contracts (owner_name, phone, license_plate, spot_id, start_date, duration_months) VALUES (?, ?, ?, ?, ?, ?)",
		c.OwnerName, c.Phone, c.LicensePlate, c.SpotID, c.StartDate, c.DurationMonths)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()

	_, err = tx.Exec("UPDATE spots SET status='租用中' WHERE id=?", c.SpotID)
	if err != nil {
		return err
	}

	err = tx.QueryRow("SELECT number FROM spots WHERE id=?", c.SpotID).Scan(&c.SpotNumber)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func ListContracts(db *sql.DB) ([]Contract, error) {
	rows, err := db.Query(`
		SELECT c.id, c.owner_name, c.phone, c.license_plate, c.spot_id,
		       c.start_date, c.duration_months, s.number
		FROM contracts c JOIN spots s ON c.spot_id = s.id
		ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var contracts []Contract
	for rows.Next() {
		var c Contract
		if err := rows.Scan(&c.ID, &c.OwnerName, &c.Phone, &c.LicensePlate,
			&c.SpotID, &c.StartDate, &c.DurationMonths, &c.SpotNumber); err != nil {
			return nil, err
		}
		c.EndDate = calcEndDate(c.StartDate, c.DurationMonths)
		contracts = append(contracts, c)
	}
	return contracts, nil
}

func CreatePayment(db *sql.DB, p *Payment) error {
	res, err := db.Exec("INSERT INTO payments (contract_id, month) VALUES (?, ?)",
		p.ContractID, p.Month)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ErrDuplicatePayment
		}
		return err
	}
	p.ID, _ = res.LastInsertId()
	return db.QueryRow("SELECT paid_at FROM payments WHERE id=?", p.ID).Scan(&p.PaidAt)
}

func ListPayments(db *sql.DB, contractID int64) ([]Payment, error) {
	rows, err := db.Query("SELECT id, contract_id, month, paid_at FROM payments WHERE contract_id=? ORDER BY month", contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var payments []Payment
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.ContractID, &p.Month, &p.PaidAt); err != nil {
			return nil, err
		}
		payments = append(payments, p)
	}
	return payments, nil
}

func ListExpiringContracts(db *sql.DB) ([]Contract, error) {
	now := time.Now()
	cutoff := now.AddDate(0, 0, 30)

	rows, err := db.Query(`
		SELECT c.id, c.owner_name, c.phone, c.license_plate, c.spot_id,
		       c.start_date, c.duration_months, s.number
		FROM contracts c JOIN spots s ON c.spot_id = s.id
		ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []Contract
	for rows.Next() {
		var c Contract
		if err := rows.Scan(&c.ID, &c.OwnerName, &c.Phone, &c.LicensePlate,
			&c.SpotID, &c.StartDate, &c.DurationMonths, &c.SpotNumber); err != nil {
			return nil, err
		}
		c.EndDate = calcEndDate(c.StartDate, c.DurationMonths)
		endDate, err := time.Parse("2006-01-02", c.EndDate)
		if err != nil {
			continue
		}
		if (endDate.After(now) || endDate.Equal(now)) && (endDate.Before(cutoff) || endDate.Equal(cutoff)) {
			result = append(result, c)
		}
	}
	return result, nil
}

func GetStats(db *sql.DB) (*Stats, error) {
	var s Stats

	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	nextMonthStart := monthStart.AddDate(0, 1, 0)

	rows, err := db.Query("SELECT start_date, duration_months FROM contracts")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var startDateStr string
		var dur int
		if err := rows.Scan(&startDateStr, &dur); err != nil {
			return nil, err
		}
		end := calcEndDate(startDateStr, dur)
		endDate, err := time.Parse("2006-01-02", end)
		if err != nil {
			continue
		}
		if (endDate.After(monthStart) || endDate.Equal(monthStart)) && endDate.Before(nextMonthStart) {
			s.ExpiringThisMonth++
		}
	}

	err = db.QueryRow("SELECT COUNT(*) FROM spots WHERE status='空闲'").Scan(&s.FreeSpots)
	if err != nil {
		return nil, err
	}

	return &s, nil
}

func calcEndDate(startDate string, durationMonths int) string {
	t, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return ""
	}
	end := t.AddDate(0, durationMonths, -1)
	return end.Format("2006-01-02")
}
