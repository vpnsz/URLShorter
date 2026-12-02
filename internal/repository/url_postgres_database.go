package repository

import (
	"URLShorter/internal/config"
	"URLShorter/migrations"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/lib/pq"
)

const (
	databaseInsertTimeout  = time.Second * 6
	databaseRequestTimeout = time.Second * 2
	databasePingTimeout    = time.Second * 2
)

const (
	insertURLQuery              string = "INSERT INTO urls(uuid, url, short_url) VALUES ($1, $2, $3)"
	selectURLQuery              string = "SELECT url FROM urls WHERE short_url=$1 LIMIT 1"
	selectURLAndRemoveFlagQuery string = "SELECT url, deleted_flag FROM urls WHERE short_url=$1 LIMIT 1"
	selectShortURLQuery         string = "SELECT short_url FROM urls WHERE url=$1 LIMIT 1"
	selectURLSByUserIDQuery     string = "SELECT short_url, url FROM urls WHERE uuid=$1"

	updateURLSRemoveFlagByUserID string = "UPDATE urls SET deleted_flag=TRUE WHERE uuid=$1 AND short_url=ANY($2)"
)

type URLPostgresDatabase struct {
	db  *sql.DB
	ctx context.Context
}

func (d *URLPostgresDatabase) MigrateUp(addr string) error {
	sourceInstance, err := iofs.New(migrations.MigrationFs, ".")
	if err != nil {
		return err
	}
	mm, err := migrate.NewWithSourceInstance("iofs", sourceInstance, addr)
	if err != nil {
		return err
	}
	err = mm.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func (d *URLPostgresDatabase) SetContext(ctx context.Context) {
	d.ctx = ctx
}

func (d *URLPostgresDatabase) Open(addr string) error {
	var err error
	d.db, err = sql.Open("pgx", addr)
	if err != nil {
		return err
	}
	return nil
}

func (d *URLPostgresDatabase) Close() {
	d.db.Close()
}

func (d *URLPostgresDatabase) getTransaction(transaction TransactionType) *sql.Tx {
	tx, f := transaction.(*sql.Tx)
	if !f {
		log.Fatal("Incorrect transaction Type")
	}
	return tx
}

func (d *URLPostgresDatabase) SaveURL(userId, shortName, url string, transaction TransactionType) error {
	tx := d.getTransaction(transaction)

	ctx, cancel := context.WithTimeout(d.ctx, databaseInsertTimeout)
	defer cancel()
	var tmp string
	err := tx.QueryRowContext(ctx, selectURLQuery, shortName).Scan(&tmp)

	if !errors.Is(err, sql.ErrNoRows) {
		return ErrSaveURL
	}

	_, err = tx.ExecContext(ctx, insertURLQuery, userId, url, shortName)

	if err != nil {
		return err
	}
	return nil
}

func (d *URLPostgresDatabase) UpSaveURL(userId, shortName, url string, transaction TransactionType) (string, error) {
	tx := d.getTransaction(transaction)

	ctx, cancel := context.WithTimeout(d.ctx, databaseInsertTimeout)
	defer cancel()
	var tmp string

	err := tx.QueryRowContext(ctx, selectShortURLQuery, url).Scan(&tmp)
	if err == nil {
		return tmp, nil
	}

	err = tx.QueryRowContext(ctx, selectURLQuery, shortName).Scan(&tmp)
	if !errors.Is(err, sql.ErrNoRows) {
		return "", ErrSaveURL
	}

	_, err = tx.ExecContext(ctx, insertURLQuery, userId, url, shortName)
	if err != nil {
		return "", err
	}

	return "", nil
}

func (d *URLPostgresDatabase) GetURLByShortName(shortName string) (string, error) {
	ctx, cancel := context.WithTimeout(d.ctx, databaseRequestTimeout)
	defer cancel()

	row := d.db.QueryRowContext(ctx, selectURLAndRemoveFlagQuery, shortName)
	err := row.Err()
	if err != nil {
		return "", err
	}

	var url string
	var deletedFlag bool

	err = row.Scan(&url, &deletedFlag)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoSuchShortName
	}
	if deletedFlag {
		return "", ErrURLMarkedAsRemove
	}
	return url, nil
}

func (d *URLPostgresDatabase) GetURLSByUserID(userID string, baseAddr string) ([]URLBatch, error) {
	ctx, cancel := context.WithTimeout(d.ctx, databaseRequestTimeout)
	defer cancel()
	rows, err := d.db.QueryContext(ctx, selectURLSByUserIDQuery, userID)
	if err != nil {
		return nil, err
	}
	var shortName, originalURL string
	result := make([]URLBatch, 0, 128)
	for rows.Next() {
		err := rows.Scan(&shortName, &originalURL)
		if errors.Is(err, sql.ErrNoRows) {
			return result, nil
		}
		shortURL, _ := url.JoinPath(baseAddr, shortName)
		result = append(result, URLBatch{ShortURL: shortURL, OriginalURL: originalURL})
	}
	return result, nil
}

func (d *URLPostgresDatabase) RemoveURLSByUserMap(userMap map[string][]string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	for userID, shortNames := range userMap {
		err = d.removeURLSByUserId(tx, userID, shortNames)
		if err != nil {
			tx.Rollback()
			return err
		}
	}
	tx.Commit()
	return nil
}

func (d *URLPostgresDatabase) removeURLSByUserId(tx *sql.Tx, userID string, shortNames []string) error {
	ctx, cancel := context.WithTimeout(d.ctx, databaseRequestTimeout)
	defer cancel()
	_, err := tx.ExecContext(ctx, updateURLSRemoveFlagByUserID, userID, pq.Array(shortNames))
	if err != nil {
		return err
	}
	return nil
}

func (d *URLPostgresDatabase) SaveToStorage(conf *config.Config) error {
	// No implementation, for PostgresSql database, already in database
	return nil
}

func (d *URLPostgresDatabase) RestoreFromStorage(conf *config.Config) error {
	// No implementation, for PostgresSql database we don't restore data in memory
	return nil
}

func (d *URLPostgresDatabase) CheckStorage() error {
	ctx, cancel := context.WithTimeout(d.ctx, databasePingTimeout)
	defer cancel()
	err := d.db.PingContext(ctx)
	if err != nil {
		fmt.Println("ERROR: ", err.Error())
		return err
	}
	return nil
}

func (d *URLPostgresDatabase) BeginTransaction() (TransactionType, error) {
	return d.db.Begin()
}

func (d *URLPostgresDatabase) RollbackTransaction(transaction TransactionType) {
	tx, f := transaction.(*sql.Tx)
	if !f {
		log.Fatal("Incorrect transaction Type")
	}
	tx.Rollback()
}

func (d *URLPostgresDatabase) CommitTransaction(transaction TransactionType) error {
	tx, f := transaction.(*sql.Tx)
	if !f {
		log.Fatal("Incorrect transaction Type")
	}
	return tx.Commit()
}
