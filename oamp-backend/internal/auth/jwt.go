// program untuk menghasilkan token JWT untuk autentikasi. Token ini berisi informasi pengguna seperti ID, username, peran, dan ID sekolah (jika ada), serta memiliki waktu kedaluwarsa 24 jam.
package auth

import (
	"os"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

func GenerateToken(userID uint, username string, role string, schoolID *uint) (string, error) {
	secret := os.Getenv("JWT_SECRET")

	claims := jwt.MapClaims{
		"user_id":   userID,
		"username":  username,
		"role":      role,
		"school_id": schoolID,
		"exp":       time.Now().Add(24 * time.Hour).Unix(),
		"iat":       time.Now().Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	return token.SignedString([]byte(secret))
}
