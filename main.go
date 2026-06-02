package main

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	_ "github.com/mattn/go-sqlite3"
)

func main() {
	port := flag.Int("port", 3647, "服务端口")
	flag.Parse()

	db, err := sql.Open("sqlite3", "./parking.db?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		log.Fatal("打开数据库失败:", err)
	}
	defer db.Close()

	if err := InitDB(db); err != nil {
		log.Fatal("初始化数据库失败:", err)
	}

	app := &App{DB: db}

	mux := http.NewServeMux()
	app.RegisterRoutes(mux)

	fs := http.FileServer(http.Dir("./static"))
	mux.Handle("/", fs)

	handler := loggingMiddleware(corsMiddleware(mux))

	addr := fmt.Sprintf(":%d", *port)
	fmt.Fprintf(os.Stderr, "停车位管理系统已启动: http://localhost:%d\n", *port)
	log.Fatal(http.ListenAndServe(addr, handler))
}
