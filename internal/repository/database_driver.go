package repository

import (
	"URLShorter/internal/config"
	"errors"
)

var ErrSaveURL = errors.New("can't save short url because already exist in url database")
var ErrNoSuchShortName = errors.New("no such short name")
var ErrURLMarkedAsRemove = errors.New("url marked as removed")
var ErrURLAlreadyExist = errors.New("url already exist")

type TransactionType any

type URLBatch struct {
	ShortURL    string `json:"short_url"`
	OriginalURL string `json:"original_url"`
}

type URLDatabaseDriver interface {
	SaveURL(userId, shortName, url string, transaction TransactionType) error
	UpSaveURL(userId, shortName, url string, transaction TransactionType) (string, error)
	GetURLByShortName(shortName string) (string, error)
	GetURLSByUserID(userID string, baseAddr string) ([]URLBatch, error)
	RemoveURLSByUserMap(userMap map[string][]string) error
	SaveToStorage(conf *config.Config) error
	RestoreFromStorage(conf *config.Config) error
	CheckStorage() error
	BeginTransaction() (TransactionType, error)
	RollbackTransaction(transaction TransactionType)
	CommitTransaction(transaction TransactionType) error
}
