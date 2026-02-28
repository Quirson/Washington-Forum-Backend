package database

import (
    "database/sql"
    "fmt"
    "log"
    "os"
    "time"
    
    _ "github.com/lib/pq"
)

var DB *sql.DB

func Init() error {
    connStr := fmt.Sprintf(
        "host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
        os.Getenv("DB_HOST"),
        os.Getenv("DB_PORT"), 
        os.Getenv("DB_USER"),
        os.Getenv("DB_PASSWORD"),
        os.Getenv("DB_NAME"),
    )
    
    var err error
    DB, err = sql.Open("postgres", connStr)
    if err != nil {
        return fmt.Errorf("erro ao abrir conexão: %v", err)
    }
    
    // Configurar pool
    DB.SetMaxOpenConns(25)
    DB.SetMaxIdleConns(5)
    DB.SetConnMaxLifetime(5 * time.Minute)
    
    // Testar conexão
    if err := DB.Ping(); err != nil {
        return fmt.Errorf("erro ao conectar ao banco: %v", err)
    }
    
    log.Println("✅ Conectado ao PostgreSQL!")
    return nil
}

func Close() error {
    if DB != nil {
        return DB.Close()
    }
    return nil
}
