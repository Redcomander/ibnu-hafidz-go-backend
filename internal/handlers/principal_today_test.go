package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/ibnu-hafidz/web-v2/internal/middleware"
	"gorm.io/gorm"
)

func setupPrincipalToday(t *testing.T, allowed bool) (*fiber.App, *gorm.DB) {
	app, db := principalTestApp(t, allowed)
	for _, sql := range []string{
		`CREATE TABLE feature_flags (id INTEGER PRIMARY KEY,key TEXT,is_enabled BOOLEAN)`,
		`CREATE TABLE lessons (id INTEGER PRIMARY KEY,nama TEXT)`,
		`CREATE TABLE substitute_logs (id INTEGER PRIMARY KEY,jadwal_formal_id INTEGER,substitute_teacher_id INTEGER,date DATE,deleted_at DATETIME)`,
		`ALTER TABLE users ADD COLUMN name TEXT`,
		`ALTER TABLE teacher_attendances ADD COLUMN user_id INTEGER DEFAULT 1`,
		`ALTER TABLE lesson_kelas_teachers ADD COLUMN lesson_id INTEGER DEFAULT 1`,
		`ALTER TABLE jadwal_formal ADD COLUMN hari TEXT DEFAULT 'Kamis'`,
		`ALTER TABLE jadwal_formal ADD COLUMN type TEXT DEFAULT 'normal'`,
		`ALTER TABLE jadwal_formal ADD COLUMN jam_mulai TEXT DEFAULT '08:00:00'`,
		`ALTER TABLE jadwal_formal ADD COLUMN jam_selesai TEXT DEFAULT '09:00:00'`,
		`ALTER TABLE jadwal_formal ADD COLUMN substitute_teacher_id INTEGER`,
		`ALTER TABLE jadwal_formal ADD COLUMN substitute_date DATE`,
		`INSERT INTO lessons(id,nama) VALUES(1,'Matematika')`,
		`UPDATE users SET name='Guru Asli' WHERE id=1`,
		`INSERT INTO users(id,name) VALUES(2,'Pengganti Baru'),(3,'Pengganti Lama')`,
		`INSERT INTO students(id,nama_lengkap,kelas_id) VALUES(3,'Ali',1)`,
		`INSERT INTO substitute_logs(id,jadwal_formal_id,substitute_teacher_id,date) VALUES(1,1,3,'2026-12-03'),(2,1,2,'2026-12-03'),(3,1,3,'2026-12-02')`,
		`INSERT INTO teacher_attendances(id,jadwal_formal_id,user_id,status,date) VALUES(3,1,1,'Dinas Luar','2026-12-03'),(4,1,2,'Hadir','2026-12-03')`,
		// A duplicate and an out-of-roster record must not turn one recorded pupil into a complete roster.
		`INSERT INTO absensis(id,student_id,jadwal_formal_id,status,tanggal) VALUES(7,1,1,'hadir','2026-12-03'),(8,2,1,'hadir','2026-12-03')`,
		`INSERT INTO jadwal_formal(id,lesson_kelas_teacher_id,jam_mulai,jam_selesai,type) VALUES(3,1,'11:00','12:00','normal'),(4,1,'09:30','10:30','normal'),(5,1,'bad','12:00','normal'),(6,1,'08:00','09:00','ramadhan')`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := NewPrincipalDashboardHandler(db)
	app.Get("/today", middleware.Permission(PrincipalDashboardPermission), func(c *fiber.Ctx) error { return h.todayAt(c, time.Date(2026, 12, 3, 10, 0, 0, 0, jakartaLocation())) })
	return app, db
}

func TestPrincipalTodayTimingCoverageAndSubstitute(t *testing.T) {
	app, _ := setupPrincipalToday(t, true)
	res, err := app.Test(httptest.NewRequest("GET", "/today?class_id=1", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result struct {
		Data             []principalTodayRow
		ReviewCount      int  `json:"review_count"`
		CalendarVerified bool `json:"calendar_verified"`
	}
	if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || len(result.Data) != 4 || result.ReviewCount != 1 || result.CalendarVerified {
		t.Fatalf("incorrect response %+v status %d", result, res.StatusCode)
	}
	byID := map[uint]principalTodayRow{}
	for _, r := range result.Data {
		byID[r.ID] = r
	}
	r := byID[1]
	if r.Recorded != 1 || r.Expected != 2 || r.OutsideRoster != 1 || r.StudentState != "partial" || r.Timing != "ended" || r.Substitute != "Pengganti Baru" || r.OriginalStatus != "Dinas" {
		t.Fatalf("incorrect roster/substitute %+v", r)
	}
	if byID[3].Timing != "upcoming" || byID[4].Timing != "ongoing" || byID[5].Timing != "unknown" {
		t.Fatalf("incorrect timings %+v", byID)
	}
}

func TestPrincipalTodayModePermissionAndFailure(t *testing.T) {
	app, db := setupPrincipalToday(t, true)
	db.Exec(`INSERT INTO feature_flags(key,is_enabled) VALUES('ramadhan_mode',TRUE)`)
	res, err := app.Test(httptest.NewRequest("GET", "/today?class_id=1", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result struct {
		Mode string
		Data []principalTodayRow
	}
	json.NewDecoder(res.Body).Decode(&result)
	if result.Mode != "ramadhan" || len(result.Data) != 1 || result.Data[0].ID != 6 {
		t.Fatalf("wrong mode %+v", result)
	}
	denied, _ := setupPrincipalToday(t, false)
	res, err = denied.Test(httptest.NewRequest("GET", "/today", nil))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("permission bypass")
	}
	db.Exec("DROP TABLE absensis")
	res, err = app.Test(httptest.NewRequest("GET", "/today", nil))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 500 {
		t.Fatal("database failure disguised as empty schedule")
	}
}

func TestPrincipalSessionBoundary(t *testing.T) {
	for _, tc := range []struct {
		hour   int
		minute int
		want   string
	}{{7, 59, "upcoming"}, {8, 0, "ongoing"}, {9, 0, "ended"}} {
		r := principalTodayRow{Start: "08:00", End: "09:00", Expected: 1, Recorded: 1}
		classifyPrincipalSession(&r, time.Date(2026, 12, 3, tc.hour, tc.minute, 0, 0, jakartaLocation()))
		if r.Timing != tc.want || r.StudentState != "complete" {
			t.Fatalf("boundary %+v", r)
		}
	}
	r := principalTodayRow{Start: "23:00", End: "01:00"}
	classifyPrincipalSession(&r, time.Now())
	if r.Timing != "unknown" || r.StudentState != "no_roster" {
		t.Fatalf("invalid overnight roster %+v", r)
	}
}
