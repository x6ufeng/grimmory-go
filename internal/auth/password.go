package auth

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// BcryptCost matches Spring's BCryptPasswordEncoder default.
const BcryptCost = 10

func HashPassword(plain string) (string, error) {
	if len(plain) < 8 || len(plain) > 72 {
		return "", fmt.Errorf("password must be between 8 and 72 characters")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(plain), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// MD5Hex is used by the KOReader sync protocol (upstream stores both
// a bcrypt/plain password and an MD5 hex digest).
func MD5Hex(plain string) string {
	sum := md5.Sum([]byte(plain))
	return hex.EncodeToString(sum[:])
}
