package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"oamp-backend/internal/config"
	"oamp-backend/internal/model"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func searchRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/participants/search", SearchParticipants)
	r.POST("/api/v1/participants/guest", CreateGuestParticipant)
	return r
}

func setupSearchDB(t *testing.T) {
	setupTestDB(t)
	if err := config.DB.AutoMigrate(&model.School{}); err != nil {
		t.Fatalf("migrate school: %v", err)
	}
}

type searchResp struct {
	Status string                  `json:"status"`
	Data   []ParticipantSearchItem `json:"data"`
}

func doSearch(t *testing.T, r *gin.Engine, query string) (int, searchResp) {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/participants/search?"+query, nil)
	r.ServeHTTP(w, req)
	var resp searchResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp
}

func TestSearchParticipants_CaseInsensitiveSubstringAndPrefixFirst(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	seedParticipant(t, "bu-alfonso1", "Budi Alfonso", 22)
	seedParticipant(t, "alfonso1", "alfonso", 9)
	seedParticipant(t, "x1", "Citra", 10)

	code, resp := doSearch(t, searchRouter(), "q=ALFON")
	if code != http.StatusOK {
		t.Fatalf("code = %d", code)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("len = %d, want 2", len(resp.Data))
	}
	if resp.Data[0].UID != "alfonso1" { // awalan didahulukan
		t.Errorf("first = %q, want alfonso1", resp.Data[0].UID)
	}
}

func TestSearchParticipants_MinCharsAndWildcardEscaped(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	seedParticipant(t, "a1", "Ani", 10)

	if code, _ := doSearch(t, searchRouter(), "q=a"); code != http.StatusBadRequest {
		t.Errorf("1 karakter harus 400, got %d", code)
	}
	// "%%" tidak boleh menjadi wildcard yang mengembalikan semua peserta.
	code, resp := doSearch(t, searchRouter(), "q=%25%25")
	if code != http.StatusOK || len(resp.Data) != 0 {
		t.Errorf("wildcard bocor: code=%d len=%d", code, len(resp.Data))
	}
}

func TestSearchParticipants_LimitClampedAndNoSensitiveFields(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	for i := 0; i < 30; i++ {
		seedParticipant(t, "u"+string(rune('a'+i%26))+string(rune('a'+i/26)), "Siswa "+string(rune('A'+i%26)), 10)
	}
	_, resp := doSearch(t, searchRouter(), "q=siswa&limit=999")
	if len(resp.Data) != searchMaxLimit {
		t.Errorf("len = %d, want %d", len(resp.Data), searchMaxLimit)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/participants/search?q=siswa&limit=1", nil)
	searchRouter().ServeHTTP(w, req)
	for _, banned := range []string{"ai_analysis", "heart_rate", "is_premium", "height"} {
		if strings.Contains(w.Body.String(), banned) {
			t.Errorf("respons memuat field sensitif %q", banned)
		}
	}
}

func postGuest(r *gin.Engine, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/api/v1/participants/guest", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestCreateGuest_BackendGeneratesSequentialUID(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	r := searchRouter()

	for i, want := range []string{"budisantoso1", "budisantoso2"} {
		w := postGuest(r, `{"name":"Budi  Santoso","age":30,"gender":"male"}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("#%d code = %d: %s", i, w.Code, w.Body.String())
		}
		var resp struct {
			Data model.Participant `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp.Data.UID != want {
			t.Errorf("#%d uid = %q, want %q", i, resp.Data.UID, want)
		}
		if resp.Data.Grade != defaultGuestGrade || resp.Data.SchoolID != nil {
			t.Errorf("grade/school salah: %+v", resp.Data)
		}
	}
}

func TestCreateGuest_IgnoresClientUIDAndValidates(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	r := searchRouter()

	w := postGuest(r, `{"uid":"HACK","name":"Rina","age":25}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var p model.Participant
	if err := config.DB.Where("uid = ?", "HACK").First(&p).Error; err == nil {
		t.Error("UID dari klien tidak boleh dipakai")
	}
	for _, bad := range []string{
		`{"name":"R","age":25}`,
		`{"name":"Rina","age":2}`,
		`{"name":"Rina","age":25,"gender":"other"}`,
		`{"age":25}`,
	} {
		if w := postGuest(r, bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s → %d, want 400", bad, w.Code)
		}
	}
}

func TestCreateGuest_NonLatinNameFallsBackToTamu(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()
	w := postGuest(searchRouter(), `{"name":"李雷","age":30}`)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"uid":"tamu1"`) {
		t.Errorf("code=%d body=%s", w.Code, w.Body.String())
	}
}

func TestGetParticipantByUID_IncludesSchoolNameWhenAvailable(t *testing.T) {
	setupSearchDB(t)
	defer cleanupTestDB()

	school := model.School{Name: "SDN 1 Contoh", Code: "SDN1"}
	if err := config.DB.Create(&school).Error; err != nil {
		t.Fatalf("create school: %v", err)
	}
	sid := school.ID
	withSchool := model.Participant{UID: "siswa1", Name: "Siswa Satu", Age: 9, Grade: "Kelas 4B", SchoolID: &sid}
	if err := config.DB.Create(&withSchool).Error; err != nil {
		t.Fatalf("create participant: %v", err)
	}
	seedParticipant(t, "umum1", "Peserta Umum", 30)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/participants/uid/:uid", GetParticipantByUID)

	get := func(uid string) string {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/participants/uid/"+uid, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s → %d", uid, w.Code)
		}
		return w.Body.String()
	}
	if body := get("siswa1"); !strings.Contains(body, `"school_name":"SDN 1 Contoh"`) || !strings.Contains(body, `"uid":"siswa1"`) {
		t.Errorf("siswa: school_name hilang atau field lama berubah: %s", body)
	}
	if body := get("umum1"); strings.Contains(body, "school_name") {
		t.Errorf("peserta umum tidak boleh memuat school_name: %s", body)
	}
}
