package service

import (
	"URLShorter/internal/repository"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"strings"
)

const shortNameLen = 8

type URLBatch struct {
	CorrelationID string `json:"correlation_id"`
	OriginalURL   string `json:"original_url"`
}

type URLResultBatch struct {
	CorrelationID string `json:"correlation_id"`
	ShortURL      string `json:"short_url"`
}

func getRandString(n int) string {
	var symbols = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	var result strings.Builder
	result.Grow(n)
	for i := 0; i < n; i++ {
		result.WriteRune(symbols[rand.Int()%len(symbols)])
	}
	return result.String()
}

func SaveURL(attempts int, userId, url string, storage repository.URLDatabaseDriver, tx repository.TransactionType) (string, error) {
	for i := 0; i < attempts; i++ {
		shortName := getRandString(shortNameLen)
		err := storage.SaveURL(userId, shortName, url, tx)
		if err == nil {
			return shortName, nil
		} else if errors.Is(err, repository.ErrSaveURL) {
			continue
		} else {
			return "", fmt.Errorf("failed to save url: %w", err)
		}
	}
	return "", repository.ErrSaveURL
}

func UpSaveURL(attempts int, userId, url string, storage repository.URLDatabaseDriver, tx repository.TransactionType) (string, error) {
	for i := 0; i < attempts; i++ {
		shortName := getRandString(shortNameLen)
		oldShortName, err := storage.UpSaveURL(userId, shortName, url, tx)
		if err == nil {
			if len(oldShortName) != 0 {
				// short name already exist
				return oldShortName, repository.ErrURLAlreadyExist
			}
			return shortName, nil
		} else if errors.Is(err, repository.ErrSaveURL) {
			continue
		} else {
			return "", fmt.Errorf("failed to save url: %w", err)
		}
	}
	return "", repository.ErrSaveURL
}

func SaveURLBatch(attempts int, userId string, urlBatch []URLBatch, storage repository.URLDatabaseDriver, baseAddr string) ([]URLResultBatch, error) {
	var result = make([]URLResultBatch, 0, cap(urlBatch))

	tx, err := storage.BeginTransaction()
	if err != nil {
		return nil, err
	}

	for _, batch := range urlBatch {
		shortName, err := SaveURL(attempts, userId, batch.OriginalURL, storage, tx)
		if err != nil {
			storage.RollbackTransaction(tx)
			return nil, err
		}
		shortURL, _ := url.JoinPath(baseAddr, shortName)
		result = append(result, URLResultBatch{CorrelationID: batch.CorrelationID, ShortURL: shortURL})
	}

	err = storage.CommitTransaction(tx)
	if err != nil {
		storage.RollbackTransaction(tx)
		return nil, err
	}
	return result, nil
}
