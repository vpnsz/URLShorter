package service

import (
	"time"

	"github.com/golang-jwt/jwt/v4"
)

type Claims struct {
	jwt.RegisteredClaims
	UserID string // uuid
}

const TOKEN_EXP = time.Hour * 3
const SECRET_KEY = "SECRET_KEY_FOR_SIGN" // TODO:! this is private, need to be store by hash not in open format

func BuildJWTToken(userID string) (string, error) {
	newClaims := Claims{RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(TOKEN_EXP))}, UserID: userID}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, newClaims)
	tokenString, err := token.SignedString([]byte(SECRET_KEY))
	if err != nil {
		return "", err
	}
	return tokenString, err
}

func ParseJWTToken(token string) (string, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (interface{}, error) {
		return []byte(SECRET_KEY), nil
	})
	if err != nil {
		return "", err
	}
	return claims.UserID, nil
}
