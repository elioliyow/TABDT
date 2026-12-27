package middleware

import (
	"crypto/subtle"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
)

// ValidateStationKey melindungi endpoint khusus stasiun game (pencarian nama peserta &
// pembuatan peserta umum). Klien desktop mengirim header X-Station-Key.
// Bila env STATION_API_KEY kosong, pengecekan dilewati (perilaku development),
// persis seperti ValidateSyncKey.
func ValidateStationKey() gin.HandlerFunc {
	key := os.Getenv("STATION_API_KEY")
	if key == "" {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		got := c.GetHeader("X-Station-Key")
		if subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status": "error", "message": "invalid station key", "data": nil,
			})
			return
		}
		c.Next()
	}
}
