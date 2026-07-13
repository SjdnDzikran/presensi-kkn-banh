package db

import (
	"database/sql"
	"fmt"
	"presensi/internal/crypto"
	"presensi/internal/oauth"
	"time"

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

func (s *Store) AddUser(username, password, location string) error {
	enc, err := crypto.Encrypt([]byte(password), s.key)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO mahasiswa (username, password_encrypted, location) VALUES ($1, $2, $3)
		 ON CONFLICT (username) DO UPDATE SET password_encrypted = $2, location = $3, updated_at = NOW()`,
		username, enc, location,
	)
	return err
}

func (s *Store) RemoveUser(username string) error {
	_, err := s.db.Exec(`DELETE FROM mahasiswa WHERE username = $1`, username)
	return err
}

func (s *Store) UpdateUserUsername(oldUsername, newUsername string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE mahasiswa SET username = $1, updated_at = NOW() WHERE username = $2`, newUsername, oldUsername); err != nil {
		return fmt.Errorf("update mahasiswa: %w", err)
	}
	if _, err := tx.Exec(`UPDATE tokens SET username = $1 WHERE username = $2`, newUsername, oldUsername); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateUserLocation(username, location string) error {
	_, err := s.db.Exec(`UPDATE mahasiswa SET location = $1, updated_at = NOW() WHERE username = $2`, location, username)
	return err
}

func (s *Store) UpdateUserPassword(username, password string) error {
	enc, err := crypto.Encrypt([]byte(password), s.key)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	_, err = s.db.Exec(`UPDATE mahasiswa SET password_encrypted = $1, updated_at = NOW() WHERE username = $2`, enc, username)
	return err
}

func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT username, location FROM mahasiswa ORDER BY username`)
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
	rows, err := s.db.Query(`SELECT username, password_encrypted, location FROM mahasiswa ORDER BY username`)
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

func (s *Store) SaveToken(username string, token oauth.TokenPair) error {
	accessEnc, err := crypto.Encrypt([]byte(token.AccessToken), s.key)
	if err != nil {
		return fmt.Errorf("encrypt access_token: %w", err)
	}
	refreshEnc, err := crypto.Encrypt([]byte(token.RefreshToken), s.key)
	if err != nil {
		return fmt.Errorf("encrypt refresh_token: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO tokens (username, access_token_encrypted, refresh_token_encrypted, expires_at)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (username) DO UPDATE SET
		   access_token_encrypted = $2,
		   refresh_token_encrypted = $3,
		   expires_at = $4,
		   updated_at = NOW()`,
		username, accessEnc, refreshEnc, token.ExpiresAt,
	)
	return err
}

func (s *Store) LoadToken(username string) (*oauth.TokenPair, error) {
	var accessEnc, refreshEnc []byte
	var expiresAt time.Time
	err := s.db.QueryRow(
		`SELECT access_token_encrypted, refresh_token_encrypted, expires_at FROM tokens WHERE username = $1`,
		username,
	).Scan(&accessEnc, &refreshEnc, &expiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	accessPlain, err := crypto.Decrypt(accessEnc, s.key)
	if err != nil {
		return nil, fmt.Errorf("decrypt access_token: %w", err)
	}
	refreshPlain, err := crypto.Decrypt(refreshEnc, s.key)
	if err != nil {
		return nil, fmt.Errorf("decrypt refresh_token: %w", err)
	}
	return &oauth.TokenPair{
		AccessToken:  string(accessPlain),
		RefreshToken: string(refreshPlain),
		ExpiresAt:    expiresAt,
	}, nil
}
