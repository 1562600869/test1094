package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

var validSpotTypes = map[string]bool{"地面": true, "地下": true, "立体": true}
var validSpotStatuses = map[string]bool{"空闲": true, "租用中": true, "维修": true}

type App struct {
	DB *sql.DB
}

func (a *App) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/spots", a.handleSpots)
	mux.HandleFunc("/api/spots/", a.handleSpotUpdate)
	mux.HandleFunc("/api/contracts", a.handleContracts)
	mux.HandleFunc("/api/payments", a.handlePayments)
	mux.HandleFunc("/api/payments/", a.handlePaymentsByContract)
	mux.HandleFunc("/api/expiring", a.handleExpiring)
	mux.HandleFunc("/api/stats", a.handleStats)
}

func (a *App) handleSpots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		spots, err := ListSpots(a.DB)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if spots == nil {
			spots = []Spot{}
		}
		writeJSON(w, http.StatusOK, spots)
	case http.MethodPost:
		var s Spot
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			writeError(w, http.StatusBadRequest, "无效的请求数据")
			return
		}
		if s.Number == "" || s.Type == "" {
			writeError(w, http.StatusBadRequest, "车位编号和类型不能为空")
			return
		}
		if !validSpotTypes[s.Type] {
			writeError(w, http.StatusBadRequest, "车位类型无效，必须为：地面、地下、立体")
			return
		}
		if s.Status == "" {
			s.Status = "空闲"
		}
		if !validSpotStatuses[s.Status] {
			writeError(w, http.StatusBadRequest, "车位状态无效，必须为：空闲、租用中、维修")
			return
		}
		if err := CreateSpot(a.DB, &s); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, s)
	default:
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (a *App) handleSpotUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	idStr := strings.TrimPrefix(r.URL.Path, "/api/spots/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的车位ID")
		return
	}
	var s Spot
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		writeError(w, http.StatusBadRequest, "无效的请求数据")
		return
	}
	if !validSpotTypes[s.Type] {
		writeError(w, http.StatusBadRequest, "车位类型无效，必须为：地面、地下、立体")
		return
	}
	if !validSpotStatuses[s.Status] {
		writeError(w, http.StatusBadRequest, "车位状态无效，必须为：空闲、租用中、维修")
		return
	}
	s.ID = id
	if err := UpdateSpot(a.DB, &s); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (a *App) handleContracts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		contracts, err := ListContracts(a.DB)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if contracts == nil {
			contracts = []Contract{}
		}
		writeJSON(w, http.StatusOK, contracts)
	case http.MethodPost:
		var c Contract
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			writeError(w, http.StatusBadRequest, "无效的请求数据")
			return
		}
		if c.OwnerName == "" || c.Phone == "" || c.LicensePlate == "" || c.StartDate == "" || c.DurationMonths <= 0 {
			writeError(w, http.StatusBadRequest, "合同信息不完整")
			return
		}
		if err := CreateContract(a.DB, &c); err != nil {
			if errors.Is(err, ErrSpotNotFree) {
				writeError(w, http.StatusConflict, err.Error())
			} else {
				writeError(w, http.StatusBadRequest, err.Error())
			}
			return
		}
		c.EndDate = calcEndDate(c.StartDate, c.DurationMonths)
		writeJSON(w, http.StatusCreated, c)
	default:
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (a *App) handlePayments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var p Payment
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "无效的请求数据")
		return
	}
	if p.ContractID <= 0 || p.Month == "" {
		writeError(w, http.StatusBadRequest, "合同ID和月份不能为空")
		return
	}
	if err := CreatePayment(a.DB, &p); err != nil {
		if errors.Is(err, ErrDuplicatePayment) {
			writeError(w, http.StatusConflict, err.Error())
		} else {
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (a *App) handlePaymentsByContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	idStr := strings.TrimPrefix(r.URL.Path, "/api/payments/")
	contractID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的合同ID")
		return
	}
	payments, err := ListPayments(a.DB, contractID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if payments == nil {
		payments = []Payment{}
	}
	writeJSON(w, http.StatusOK, payments)
}

func (a *App) handleExpiring(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	contracts, err := ListExpiringContracts(a.DB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if contracts == nil {
		contracts = []Contract{}
	}
	writeJSON(w, http.StatusOK, contracts)
}

func (a *App) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	stats, err := GetStats(a.DB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Printf("[%s] %s %s\n", r.Method, r.URL.Path, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}
