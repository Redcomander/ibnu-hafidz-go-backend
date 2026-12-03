package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/ibnu-hafidz/web-v2/internal/middleware"
	"github.com/ibnu-hafidz/web-v2/internal/models"
	"gorm.io/gorm"
)

func principalTestApp(t *testing.T, allowed bool) (*fiber.App, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	for _, sql := range []string{
		`CREATE TABLE kelas (id INTEGER PRIMARY KEY,nama TEXT,tingkat TEXT,deleted_at DATETIME)`,
		`CREATE TABLE students (id INTEGER PRIMARY KEY,nama_lengkap TEXT,kelas_id INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY,deleted_at DATETIME)`,
		`CREATE TABLE lesson_kelas_teachers (id INTEGER PRIMARY KEY,kelas_id INTEGER,user_id INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE jadwal_formal (id INTEGER PRIMARY KEY,lesson_kelas_teacher_id INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE absensis (id INTEGER PRIMARY KEY,student_id INTEGER,jadwal_formal_id INTEGER,status TEXT,tanggal DATE,deleted_at DATETIME)`,
		`CREATE TABLE teacher_attendances (id INTEGER PRIMARY KEY,jadwal_formal_id INTEGER,jadwal_diniyyah_id INTEGER,status TEXT,date DATE,deleted_at DATETIME)`,
		`INSERT INTO kelas(id,nama,tingkat) VALUES (1,'7 A','SMP'),(2,'10 B','SMA')`,
		`INSERT INTO students(id,nama_lengkap,kelas_id) VALUES (1,'Ahmad',1),(2,'Zaid',2)`,
		`INSERT INTO users(id) VALUES(1)`,
		`INSERT INTO lesson_kelas_teachers(id,kelas_id,user_id) VALUES(1,1,1),(2,2,1)`,
		`INSERT INTO jadwal_formal(id,lesson_kelas_teacher_id) VALUES(1,1),(2,2)`,
		`INSERT INTO absensis(id,student_id,jadwal_formal_id,status,tanggal,deleted_at) VALUES(1,1,1,'alpa','2026-12-01',NULL),(2,1,1,'Alpha','2026-12-02',NULL),(3,2,2,'hadir','2026-12-02',NULL),(4,1,1,'hadir','2027-01-01',NULL),(5,1,1,'sakit','2026-12-02','2026-12-02'),(6,1,1,'tidak_hadir','2026-12-03',NULL)`,
		`INSERT INTO teacher_attendances(id,jadwal_formal_id,jadwal_diniyyah_id,status,date) VALUES(1,1,NULL,'Dinas Luar','2026-12-01'),(2,NULL,88,'hadir','2026-12-01')`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		perms := []models.Permission{{Name: "dashboard.view"}}
		if allowed {
			perms = append(perms, models.Permission{Name: PrincipalDashboardPermission})
		}
		c.Locals("userID", uint(1))
		c.Locals("user", &models.User{Roles: []models.Role{{Name: "kepala_sekolah", Permissions: perms}}})
		return c.Next()
	})
	h := NewPrincipalDashboardHandler(db)
	app.Get("/summary", middleware.Permission(PrincipalDashboardPermission), h.Summary)
	app.Get("/students", middleware.Permission(PrincipalDashboardPermission), h.Students)
	return app, db
}

func TestPrincipalSummaryFormalScopeAndLegacyStatuses(t *testing.T) {
	app, db := principalTestApp(t, true)
	res, err := app.Test(httptest.NewRequest("GET", "/summary?month=2026-12", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result struct {
		Students           PrincipalAttendanceCounts
		Teachers           PrincipalAttendanceCounts
		RegisteredStudents int64                  `json:"registered_students"`
		AssignedTeachers   int64                  `json:"assigned_teachers"`
		ByClass            []principalClassCounts `json:"by_class"`
		Trend              []principalTrend
	}
	if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || result.Students.Total != 4 || result.Students.Alpha != 3 || result.Students.Hadir != 1 || result.Teachers.Total != 1 || result.Teachers.Dinas != 1 || result.RegisteredStudents != 2 || result.AssignedTeachers != 1 || len(result.ByClass) != 2 || len(result.Trend) != 3 {
		t.Fatalf("incorrect result: %+v", result)
	}
	if result.ByClass[1].ID != 1 || result.ByClass[1].Nama != "7 A" || result.ByClass[1].Alpha != 3 || result.Trend[0].Alpha != 1 {
		t.Fatalf("incorrect grouped statistics: %+v %+v", result.ByClass, result.Trend)
	}
	// Archived schedules retain historical records; reads must not mutate attendance.
	db.Exec("UPDATE jadwal_formal SET deleted_at='2026-12-03' WHERE id=1")
	res, err = app.Test(httptest.NewRequest("GET", "/students?month=2026-12&class_id=1&search=Ahmad", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var rows struct {
		Total int
		Data  []principalStudentRow
	}
	json.NewDecoder(res.Body).Decode(&rows)
	if rows.Total != 1 || len(rows.Data) != 1 || rows.Data[0].Alpha != 3 {
		t.Fatalf("incorrect class detail: %+v", rows)
	}
	var count int64
	db.Table("absensis").Count(&count)
	if count != 6 {
		t.Fatal("attendance changed")
	}
}

func TestPrincipalValidationAndPermission(t *testing.T) {
	app, _ := principalTestApp(t, true)
	for _, url := range []string{"/summary?month=bad", "/summary?month=2026-13", "/summary?class_id=0", "/summary?class_id=1%20OR%201=1", "/students?page=-1"} {
		res, err := app.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Fatalf("%s returned %d", url, res.StatusCode)
		}
	}
	denied, _ := principalTestApp(t, false)
	for _, url := range []string{"/summary", "/students"} {
		res, err := denied.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatalf("dashboard.view bypassed principal permission: %d", res.StatusCode)
		}
	}
}
