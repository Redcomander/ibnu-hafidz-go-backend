package handlers

import (
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/ibnu-hafidz/web-v2/internal/models"
	"gorm.io/gorm"
)

const PrincipalDashboardPermission = "principal_dashboard.view"

type PrincipalDashboardHandler struct{ db *gorm.DB }

func NewPrincipalDashboardHandler(db *gorm.DB) *PrincipalDashboardHandler {
	return &PrincipalDashboardHandler{db: db}
}

type principalPeriod struct {
	start, end string
	classID    uint
}

func parsePrincipalPeriod(c *fiber.Ctx) (principalPeriod, error) {
	month := c.Query("month", time.Now().In(jakartaLocation()).Format("2006-01"))
	start, err := time.ParseInLocation("2006-01", month, jakartaLocation())
	if err != nil || start.Year() < 2000 || start.Year() > 2100 {
		return principalPeriod{}, fiber.NewError(400, "Periode harus YYYY-MM (2000–2100)")
	}
	p := principalPeriod{start: start.Format("2006-01-02"), end: start.AddDate(0, 1, 0).Format("2006-01-02")}
	if value := c.Query("class_id"); value != "" {
		id, err := strconv.ParseUint(value, 10, 32)
		if err != nil || id == 0 {
			return p, fiber.NewError(400, "Kelas tidak valid")
		}
		p.classID = uint(id)
	}
	return p, nil
}

// Only recorded formal sessions are aggregated. No absence is inferred from missing rows.
const principalCounts = `COUNT(*) AS total,
 SUM(CASE WHEN LOWER(TRIM(a.status))='hadir' THEN 1 ELSE 0 END) AS hadir,
 SUM(CASE WHEN LOWER(TRIM(a.status))='izin' THEN 1 ELSE 0 END) AS izin,
 SUM(CASE WHEN LOWER(TRIM(a.status))='sakit' THEN 1 ELSE 0 END) AS sakit,
 SUM(CASE WHEN LOWER(TRIM(a.status)) IN ('alpa','alpha','tidak_hadir') THEN 1 ELSE 0 END) AS alpha,
 SUM(CASE WHEN LOWER(TRIM(a.status)) IN ('dinas','dinas luar','dinas_luar') THEN 1 ELSE 0 END) AS dinas`

type PrincipalAttendanceCounts struct {
	Total int64 `json:"total"`
	Hadir int64 `json:"hadir"`
	Izin  int64 `json:"izin"`
	Sakit int64 `json:"sakit"`
	Alpha int64 `json:"alpha"`
	Dinas int64 `json:"dinas"`
}
type PrincipalClassOption struct {
	ID      uint   `json:"id"`
	Nama    string `json:"nama"`
	Tingkat string `json:"tingkat"`
}
type principalClassCounts struct {
	PrincipalClassOption
	PrincipalAttendanceCounts
}
type principalTrend struct {
	Date string `json:"date"`
	PrincipalAttendanceCounts
}

type principalStudentRow struct {
	ID                        uint   `json:"id"`
	Name                      string `json:"name"`
	PrincipalAttendanceCounts `gorm:"embedded"`
}

func (h *PrincipalDashboardHandler) attendance(p principalPeriod, teacher bool) *gorm.DB {
	table, date := "absensis a", "a.tanggal"
	if teacher {
		table, date = "teacher_attendances a", "a.date"
	}
	q := h.db.Table(table).
		Joins("JOIN jadwal_formal j ON j.id=a.jadwal_formal_id").
		Joins("JOIN lesson_kelas_teachers l ON l.id=j.lesson_kelas_teacher_id").
		Joins("JOIN kelas k ON k.id=l.kelas_id").
		Where("a.deleted_at IS NULL AND "+date+">=? AND "+date+"<?", p.start, p.end)
	// Retain recorded historical attendance even when its schedule/class is archived.
	if p.classID != 0 {
		q = q.Where("k.id=?", p.classID)
	}
	return q
}

func (h *PrincipalDashboardHandler) Summary(c *fiber.Ctx) error {
	p, err := parsePrincipalPeriod(c)
	if err != nil {
		return err
	}
	c.Set("Cache-Control", "no-store")
	classes := []PrincipalClassOption{}
	if err = h.db.Model(&models.Kelas{}).Select("id,nama,tingkat").Order("tingkat,nama,id").Scan(&classes).Error; err != nil {
		return err
	}
	var students, teachers int64
	q := h.db.Model(&models.Student{}).Joins("JOIN kelas k ON k.id=students.kelas_id AND k.deleted_at IS NULL")
	if p.classID != 0 {
		q = q.Where("k.id=?", p.classID)
	}
	if err = q.Count(&students).Error; err != nil {
		return err
	}
	tq := h.db.Model(&models.LessonTeacher{}).Joins("JOIN kelas k ON k.id=lesson_kelas_teachers.kelas_id AND k.deleted_at IS NULL").Joins("JOIN users u ON u.id=lesson_kelas_teachers.user_id AND u.deleted_at IS NULL")
	if p.classID != 0 {
		tq = tq.Where("k.id=?", p.classID)
	}
	if err = tq.Distinct("lesson_kelas_teachers.user_id").Count(&teachers).Error; err != nil {
		return err
	}
	var studentSummary, teacherSummary PrincipalAttendanceCounts
	if err = h.attendance(p, false).Select(principalCounts).Scan(&studentSummary).Error; err != nil {
		return err
	}
	if err = h.attendance(p, true).Select(principalCounts).Scan(&teacherSummary).Error; err != nil {
		return err
	}
	byClass := []principalClassCounts{}
	if err = h.attendance(p, false).Select("k.id,k.nama,k.tingkat," + principalCounts).Group("k.id,k.nama,k.tingkat").Order("k.tingkat,k.nama,k.id").Scan(&byClass).Error; err != nil {
		return err
	}
	trend := []principalTrend{}
	if err = h.attendance(p, false).Select("DATE(a.tanggal) AS date," + principalCounts).Group("DATE(a.tanggal)").Order("DATE(a.tanggal)").Scan(&trend).Error; err != nil {
		return err
	}
	return c.JSON(fiber.Map{"month": p.start[:7], "class_id": p.classID, "updated_at": time.Now().UTC(), "classes": classes, "registered_students": students, "assigned_teachers": teachers, "students": studentSummary, "teachers": teacherSummary, "by_class": byClass, "trend": trend})
}

func (h *PrincipalDashboardHandler) Students(c *fiber.Ctx) error {
	p, err := parsePrincipalPeriod(c)
	if err != nil {
		return err
	}
	page, err := strconv.Atoi(c.Query("page", "1"))
	if err != nil || page < 1 || page > 10000 {
		return fiber.NewError(400, "Halaman tidak valid")
	}
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 150 {
		return fiber.NewError(400, "Pencarian terlalu panjang")
	}
	query := func() *gorm.DB {
		q := h.attendance(p, false).Joins("JOIN students s ON s.id=a.student_id")
		if search != "" {
			q = q.Where("s.nama_lengkap LIKE ?", "%"+search+"%")
		}
		return q
	}
	var total int64
	if err = query().Distinct("s.id").Count(&total).Error; err != nil {
		return err
	}
	rows := []principalStudentRow{}
	if err = query().Select("s.id,s.nama_lengkap AS name," + principalCounts).Group("s.id,s.nama_lengkap").Order("alpha DESC,s.nama_lengkap,s.id").Limit(20).Offset((page - 1) * 20).Scan(&rows).Error; err != nil {
		return err
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"data": rows, "total": total, "page": page, "total_pages": (total + 19) / 20})
}
