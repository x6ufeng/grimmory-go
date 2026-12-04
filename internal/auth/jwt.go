package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	Issuer                 = "booklore"
	AccessTokenTTL         = 2 * time.Hour
	AccessTokenExpirySecs  = int64(AccessTokenTTL / time.Second) // 7200, matches upstream
	RefreshTokenTTL        = 30 * 24 * time.Hour
	MinSecretBytes         = 32
	ClaimUserID            = "userId"
	ClaimScope             = "scope"
	ClaimIsDefaultPassword = "isDefaultPassword"
	AccessScope            = "api"
)

// Claims is the JWT payload used by the Angular client and this server.
type Claims struct {
	UserID            int64  `json:"userId"`
	Scope             string `json:"scope"`
	IsDefaultPassword bool   `json:"isDefaultPassword"`
	jwt.RegisteredClaims
}

func GenerateSecret() (string, error) {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func SignAccessToken(secret, username string, userID int64, isDefaultPassword bool) (string, error) {
	if len(secret) < MinSecretBytes {
		return "", fmt.Errorf("JWT secret must be at least %d bytes", MinSecretBytes)
	}
	now := time.Now()
	claims := Claims{
		UserID:            userID,
		Scope:             AccessScope,
		IsDefaultPassword: isDefaultPassword,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    Issuer,
			Subject:   username,
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString([]byte(secret))
}

func ParseAccessToken(secret, token string) (*Claims, error) {
	if len(secret) < MinSecretBytes {
		return nil, fmt.Errorf("JWT secret must be at least %d bytes", MinSecretBytes)
	}
	parsed, err := jwt.ParseWithClaims(token, &Claims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(secret), nil
	}, jwt.WithIssuer(Issuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return nil, err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || !parsed.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	if claims.Scope != "" && claims.Scope != AccessScope {
		return nil, fmt.Errorf("invalid scope")
	}
	return claims, nil
}

func NewRefreshToken() string {
	return uuid.NewString() + uuid.NewString()
}
