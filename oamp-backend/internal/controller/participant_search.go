package controller

import (
	"fmt"
	"log"
	"net/http"
	"oamp-backend/internal/config"
	"oamp-backend/internal/model"
	"oamp-backend/pkg/response"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const (
	searchMinChars     = 2
	searchMaxChars     = 50
	searchDefaultLimit = 8
	searchMaxLimit     = 20
	defaultGuestGrade  = "Kelas Lainnya"
)

// ParticipantSearchItem — hanya field yang dibutuhkan stasiun untuk memilih nama.
// Sengaja TIDAK menyertakan data kesehatan/AI/skor.
type ParticipantSearchItem struct {
	UID        string `json:"uid"`
	Name       string `json:"name"`
	Age        int    `json:"age"`
	Grade      string `json:"grade"`
	Gender     string `json:"gender"`
	SchoolName string `json:"school_name"`
}

// escapeLike menetralkan wildcard LIKE agar input "%" atau "_" dicari apa adanya.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// SearchParticipants — GET /api/v1/participants/search?q=<nama>&limit=<n>
// Pencarian substring (tidak peka huruf besar/kecil), maksimum searchMaxLimit baris.
// Nama yang diawali kata kunci diurutkan lebih dulu.
func SearchParticipants(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(q) < searchMinChars {
		response.Error(c, http.StatusBadRequest,
			fmt.Sprintf("Query minimal %d karakter", searchMinChars))
		return
	}
	if utf8.RuneCountInString(q) > searchMaxChars {
		q = string([]rune(q)[:searchMaxChars])
	}

	limit := searchDefaultLimit
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > searchMaxLimit {
		limit = searchMaxLimit
	}

	needle := escapeLike(strings.ToLower(q))
	rows := []ParticipantSearchItem{}
	// Raw SQL (seperti query lain di controller ini) agar urutan "awalan dulu" pasti benar.
	// LOWER()+LIKE ... ESCAPE jalan di PostgreSQL (produksi) maupun SQLite (test).
	const sqlSearch = `
		SELECT p.uid, p.name, p.age, p.grade, p.gender, COALESCE(s.name, '') AS school_name
		FROM participants p
		LEFT JOIN schools s ON s.id = p.school_id
		WHERE LOWER(p.name) LIKE ? ESCAPE '\'
		ORDER BY CASE WHEN LOWER(p.name) LIKE ? ESCAPE '\' THEN 0 ELSE 1 END, p.name ASC, p.uid ASC
		LIMIT ?`
	err := config.DB.Raw(sqlSearch, "%"+needle+"%", needle+"%", limit).Scan(&rows).Error
	if err != nil {
		log.Printf("[participant-search] query error: %v", err)
		response.Error(c, http.StatusInternalServerError, "Failed to search participants")
		return
	}

	response.OKWithMessage(c, "", rows)
}

// GuestRegistration — body untuk peserta umum. UID TIDAK diterima dari klien.
type GuestRegistration struct {
	Name   string `json:"name" binding:"required,min=2,max=100"`
	Age    int    `json:"age" binding:"required,gte=3,lte=120"`
	Gender string `json:"gender" binding:"omitempty,oneof=male female"`
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func cleanDisplayName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func participantUIDExists(uid string) (bool, error) {
	var n int64
	if err := config.DB.Model(&model.Participant{}).Where("uid = ?", uid).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateGuestParticipant — POST /api/v1/participants/guest
// Membuat peserta umum/tamu TANPA login dan TANPA UID dari klien: backend yang membuat UID
// (nama bersih + nomor urut, sama dengan skema UID otomatis guru). Tidak terikat sekolah.
func CreateGuestParticipant(c *gin.Context) {
	var req GuestRegistration
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, response.FormatBindError(err))
		return
	}
	name := cleanDisplayName(req.Name)
	if utf8.RuneCountInString(name) < 2 {
		response.Error(c, http.StatusBadRequest, "Name is required")
		return
	}

	base := nonAlnum.ReplaceAllString(strings.ToLower(name), "")
	if base == "" {
		base = "tamu"
	}
	if len(base) > 30 {
		base = base[:30]
	}

	grade := strings.TrimSpace(os.Getenv("GUEST_GRADE"))
	if grade == "" {
		grade = defaultGuestGrade
	}

	participant := model.Participant{
		Name:     name,
		Age:      req.Age,
		Grade:    grade,
		Gender:   req.Gender,
		SchoolID: nil,
	}

	number := 1
	for attempt := 0; attempt < 20; attempt++ {
		candidate := fmt.Sprintf("%s%d", base, number)
		exists, err := participantUIDExists(candidate)
		if err != nil {
			log.Printf("[guest] cek UID %s gagal: %v", candidate, err)
			response.Error(c, http.StatusInternalServerError, "Failed to generate participant UID")
			return
		}
		if exists {
			number++
			continue
		}
		participant.UID = candidate
		participant.ID = 0
		if err := config.DB.Create(&participant).Error; err != nil {
			// Balapan: UID yang sama dibuat request lain di antara cek dan insert.
			if taken, _ := participantUIDExists(candidate); taken {
				number++
				continue
			}
			log.Printf("[guest] insert gagal: %v", err)
			response.Error(c, http.StatusInternalServerError, "Failed to register participant")
			return
		}
		response.CreatedWithMessage(c, "Guest participant registered successfully", participant)
		return
	}
	response.Error(c, http.StatusInternalServerError, "Failed to generate participant UID")
}
