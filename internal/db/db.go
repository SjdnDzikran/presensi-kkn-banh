package db

import (
	"database/sql"
	"fmt"
	"presensi/internal/crypto"

	_ "github.com/lib/pq"
)

type User struct {
	Username string
	Password string
	Location string
}

type Store struct {
	db  *sql.DB
	key []byte
}

func New(dsn string, encryptionKeyEnv string) (*Store, error) {
	key, err := crypto.KeyFromEnv(encryptionKeyEnv)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("db open: %w", err)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("db ping: %w", err)
	}
	return &Store{db: db, key: key}, nil
}

func (s *Store) Init() error {
	q := `CREATE TABLE IF NOT EXISTS users (
		id SERIAL PRIMARY KEY,
		username TEXT UNIQUE NOT NULL,
		password_encrypted BYTEA NOT NULL,
		location TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`
	_, err := s.db.Exec(q)
	return err
}

func (s *Store) AddUser(username, password, location string) error {
	enc, err := crypto.Encrypt([]byte(password), s.key)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO users (username, password_encrypted, location) VALUES ($1, $2, $3)
		 ON CONFLICT (username) DO UPDATE SET password_encrypted = $2, location = $3, updated_at = NOW()`,
		username, enc, location,
	)
	return err
}

func (s *Store) RemoveUser(username string) error {
	_, err := s.db.Exec(`DELETE FROM users WHERE username = $1`, username)
	return err
}

func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT username, location FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.Username, &u.Location); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) LoadUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT username, password_encrypted, location FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var enc []byte
		var u User
		if err := rows.Scan(&u.Username, &enc, &u.Location); err != nil {
			return nil, err
		}
		plain, err := crypto.Decrypt(enc, s.key)
		if err != nil {
			return nil, fmt.Errorf("decrypt %s: %w", u.Username, err)
		}
		u.Password = string(plain)
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) Close() error {
	return s.db.Close()
}
