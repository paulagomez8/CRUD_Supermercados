package config

import (
	"database/sql"
	"log"

	_ "github.com/go-sql-driver/mysql"
)

func Connect() *sql.DB {
	db, err := sql.Open("mysql", "root:12345678@tcp(127.0.0.1:3306)/ejercicio?parseTime=true")
	if err != nil {
		log.Fatal("Error conectando a MySQL:", err)
	}
	if err = db.Ping(); err != nil {
		log.Fatal("Ping falló:", err)
	}
	log.Println("✓ Base de datos conectada")
	return db
}
