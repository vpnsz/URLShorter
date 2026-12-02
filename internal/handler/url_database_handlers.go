package handler

import (
	"URLShorter/internal/config"
	"URLShorter/internal/repository"
	"URLShorter/internal/service"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"

	"github.com/google/uuid"
)

const jwtCookieName = "jwt-token"

type jsonSaveURLRequest struct {
	URL string `json:"url"`
}

type URLDatabaseController struct {
	Config   *config.Config
	Database repository.URLDatabaseDriver
}

func (c *URLDatabaseController) createUserIDCookie(writer http.ResponseWriter) (userID string, err error) {
	userID = uuid.New().String()
	jwtToken, err := service.BuildJWTToken(userID)
	if err != nil {
		return "", err
	}
	cookie := &http.Cookie{
		Name:  jwtCookieName,
		Value: jwtToken,
	}
	http.SetCookie(writer, cookie)
	return userID, nil
}

func (c *URLDatabaseController) setJWTTokenCookie(writer http.ResponseWriter, request *http.Request) (string, error) {
	cookie, err := request.Cookie(jwtCookieName)
	var userID string
	if err != nil {
		userID, err = c.createUserIDCookie(writer)
		if err != nil {
			return "", err
		}
		return userID, nil
	}
	userID, err = service.ParseJWTToken(cookie.Value)
	if err != nil {
		userID, err = c.createUserIDCookie(writer)
		if err != nil {
			return "", err
		}
		return userID, nil
	}
	http.SetCookie(writer, cookie)
	return userID, nil
}

func (c *URLDatabaseController) trySaveURL(url string, writer http.ResponseWriter, request *http.Request) (string, error) {
	tx, err := c.Database.BeginTransaction()
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return "", nil
	}

	userId, err := c.setJWTTokenCookie(writer, request)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		c.Database.RollbackTransaction(tx)
		return "", nil
	}

	shortName, err := service.UpSaveURL(20, userId, url, c.Database, tx)
	if err != nil {
		if errors.Is(err, repository.ErrURLAlreadyExist) {
			c.Database.RollbackTransaction(tx)
			return shortName, err
		} else if errors.Is(err, repository.ErrSaveURL) {
			writer.WriteHeader(http.StatusInternalServerError)
			c.Database.RollbackTransaction(tx)
			return "", nil
		}
		log.Printf("Error: %s", err.Error())
		writer.WriteHeader(http.StatusInternalServerError)
		c.Database.RollbackTransaction(tx)
		return "", nil
	}
	c.Database.CommitTransaction(tx)
	return shortName, nil
}

func (c *URLDatabaseController) trySaveURLBatch(urlBatch []service.URLBatch, writer http.ResponseWriter, request *http.Request) []service.URLResultBatch {
	userId, err := c.setJWTTokenCookie(writer, request)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return nil
	}
	resultURLBatch, err := service.SaveURLBatch(20, userId, urlBatch, c.Database, c.Config.BaseShorterAddr)
	if err != nil {
		if errors.Is(err, repository.ErrSaveURL) {
			writer.WriteHeader(http.StatusInternalServerError)
			return nil
		}
		log.Printf("Error: %s", err.Error())
		writer.WriteHeader(http.StatusInternalServerError)
		return nil
	}
	return resultURLBatch
}

func (c *URLDatabaseController) SaveURLHandler(writer http.ResponseWriter, request *http.Request) {
	buff, err := io.ReadAll(request.Body)
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	shortName, err := c.trySaveURL(string(buff), writer, request)
	if len(shortName) == 0 {
		return
	}
	responseBody, _ := url.JoinPath(c.Config.BaseShorterAddr, shortName) // игнорируем ошибку, так-как url всегда valid
	writer.Header().Set("Content-Type", "text/plain")

	if errors.Is(err, repository.ErrURLAlreadyExist) {
		writer.WriteHeader(http.StatusConflict)
	} else {
		writer.WriteHeader(http.StatusCreated)
	}

	writer.Write([]byte(responseBody))
}

func (c *URLDatabaseController) GetURLHandler(writer http.ResponseWriter, request *http.Request) {
	var shortName = request.PathValue("id")
	if len(shortName) == 0 {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	url, err := c.Database.GetURLByShortName(shortName)

	if err != nil {
		if errors.Is(err, repository.ErrURLMarkedAsRemove) {
			writer.WriteHeader(http.StatusGone)
			return
		}
		writer.WriteHeader(http.StatusBadRequest)
		return
	}

	writer.Header().Add("Location", url)
	writer.WriteHeader(http.StatusTemporaryRedirect)
}

func (c *URLDatabaseController) GetURLSHandler(writer http.ResponseWriter, request *http.Request) {
	userID, err := c.setJWTTokenCookie(writer, request)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	// TODO: не совсем понял где нужно обрабатываь http.StatusUnauthorized, но тесты работают и так
	urls, err := c.Database.GetURLSByUserID(userID, c.Config.BaseShorterAddr)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	if len(urls) == 0 {
		writer.WriteHeader(http.StatusNoContent)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	if err = json.NewEncoder(writer).Encode(urls); err != nil {
		log.Printf("Error: %s", err.Error())
	}
}

func (c *URLDatabaseController) JSONSaveURLHandler(writer http.ResponseWriter, request *http.Request) {
	var jsonBody jsonSaveURLRequest
	if err := json.NewDecoder(request.Body).Decode(&jsonBody); err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	shortName, err := c.trySaveURL(jsonBody.URL, writer, request)
	if len(shortName) == 0 {
		return
	}
	responseBody, _ := url.JoinPath(c.Config.BaseShorterAddr, shortName) // игнорируем ошибку, так-как url всегда valid
	writer.Header().Set("Content-Type", "application/json")

	if errors.Is(err, repository.ErrURLAlreadyExist) {
		writer.WriteHeader(http.StatusConflict)
	} else {
		writer.WriteHeader(http.StatusCreated)
	}

	if err := json.NewEncoder(writer).Encode(json.RawMessage(fmt.Sprintf(`{"result": "%s"}`, responseBody))); err != nil {
		log.Printf("Error: %s", err.Error())
	}
}

func (c *URLDatabaseController) JSONSaveURLBatchHandler(writer http.ResponseWriter, request *http.Request) {
	decoder := json.NewDecoder(request.Body)
	// read open bracket [
	_, err := decoder.Token()
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	// read open bracket [

	// read batch Tokens
	var batches []service.URLBatch
	for decoder.More() {
		var batch service.URLBatch
		if err := decoder.Decode(&batch); err != nil {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		batches = append(batches, batch)
	}
	// read batch Tokens

	// read close bracket ]
	_, err = decoder.Token()
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	// read close bracket ]
	resultBatches := c.trySaveURLBatch(batches, writer, request)
	if resultBatches == nil {
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusCreated)
	if err = json.NewEncoder(writer).Encode(resultBatches); err != nil {
		log.Printf("Error: %s", err.Error())
	}
}

// TODO: remove global, maybe in controller
var deleteURLFanIn = service.NewDynamicFanIn(2048)
var deleteURLFanInOnce sync.Once

func (c *URLDatabaseController) JSONRemoveURLBatchHandler(writer http.ResponseWriter, request *http.Request) {
	deleteURLFanInOnce.Do(func() {
		deleteURLFanIn.RunWaiter(c.Database.RemoveURLSByUserMap)
	})

	userID, err := c.setJWTTokenCookie(writer, request)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	decoder := json.NewDecoder(request.Body)
	// read open bracket [
	_, err = decoder.Token()
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	// read open bracket [

	fanInChan, waiter := deleteURLFanIn.GetWriteChan()
	defer waiter.Done()

	for decoder.More() {
		var shortName string
		if err := decoder.Decode(&shortName); err != nil {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		fanInChan <- service.UserIDShortName{UserID: userID, ShortName: shortName}
	}

	// read close bracket ]
	_, err = decoder.Token()
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	// read close bracket ]
	writer.WriteHeader(http.StatusAccepted)
}

func (c *URLDatabaseController) PingHandler(writer http.ResponseWriter, request *http.Request) {
	err := c.Database.CheckStorage()
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusOK)
}
