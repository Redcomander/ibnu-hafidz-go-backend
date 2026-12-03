package handlers

import (
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/ibnu-hafidz/web-v2/internal/models"
	"gorm.io/gorm"
)

type principalTodayRow struct {
	ID             uint   `json:"id"`
	ClassID        uint   `json:"class_id"`
	ClassName      string `json:"class_name"`
	Level          string `json:"level"`
	Lesson         string `json:"lesson"`
	Teacher        string `json:"teacher"`
	Substitute     string `json:"substitute"`
	Start          string `gorm:"column:start_time" json:"start"`
	End            string `gorm:"column:end_time" json:"end"`
	Expected       int64  `json:"expected"`
	Recorded       int64  `json:"recorded"`
	OutsideRoster  int64  `json:"outside_roster"`
	OriginalStatus string `json:"original_status"`
	Timing         string `json:"timing"`
	StudentState   string `json:"student_state"`
}

func classifyPrincipalSession(row *principalTodayRow, now time.Time) {
	row.StudentState = "empty"
	if row.Expected == 0 {
		row.StudentState = "no_roster"
	} else if row.Recorded >= row.Expected {
		row.StudentState = "complete"
	} else if row.Recorded > 0 {
		row.StudentState = "partial"
	}
	row.Timing = "unknown"
	parseClock := func(s string) (time.Time, error) {
		layout := "15:04:05"
		if len(s) == 5 {
			layout = "15:04"
		}
		return time.Parse(layout, s)
	}
	start, e1 := parseClock(row.Start)
	end, e2 := parseClock(row.End)
	if e1 != nil || e2 != nil || !end.After(start) {
		return
	}
	clock := now.Hour()*3600 + now.Minute()*60 + now.Second()
	s := start.Hour()*3600 + start.Minute()*60 + start.Second()
	e := end.Hour()*3600 + end.Minute()*60 + end.Second()
	switch {
	case clock < s:
		row.Timing = "upcoming"
	case clock < e:
		row.Timing = "ongoing"
	default:
		row.Timing = "ended"
	}
}

func (h *PrincipalDashboardHandler) Today(c *fiber.Ctx) error {
	return h.todayAt(c, time.Now().In(jakartaLocation()))
}

// Today deliberately does not reconstruct historical calendars or infer teacher presence from assignments.
func (h *PrincipalDashboardHandler) todayAt(c *fiber.Ctx, now time.Time) error {
	p, err := parsePrincipalPeriod(c)
	if err != nil {
		return err
	}
	now = now.In(jakartaLocation())
	date, end := now.Format("2006-01-02"), now.AddDate(0, 0, 1).Format("2006-01-02")
	var flag models.FeatureFlag
	err = h.db.Where("`key`=?", "ramadhan_mode").First(&flag).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	mode := "normal"
	if flag.IsEnabled {
		mode = "ramadhan"
	}
	days := []string{"ahad", "senin", "selasa", "rabu", "kamis", "jumat", "sabtu"}
	dayNames := []string{days[now.Weekday()]}
	if now.Weekday() == time.Sunday {
		dayNames = append(dayNames, "minggu")
	}
	q := h.db.Table("jadwal_formal j").
		Joins("JOIN lesson_kelas_teachers l ON l.id=j.lesson_kelas_teacher_id AND l.deleted_at IS NULL").
		Joins("JOIN kelas k ON k.id=l.kelas_id AND k.deleted_at IS NULL").
		Joins("LEFT JOIN lessons ls ON ls.id=l.lesson_id").
		Joins("LEFT JOIN users u ON u.id=l.user_id").
		Joins(`LEFT JOIN substitute_logs sl ON sl.id=(SELECT MAX(sl2.id) FROM substitute_logs sl2 WHERE sl2.jadwal_formal_id=j.id AND sl2.date>=? AND sl2.date<? AND sl2.deleted_at IS NULL)`, date, end).
		Joins(`LEFT JOIN users su ON su.id=COALESCE(sl.substitute_teacher_id,CASE WHEN j.substitute_date>=? AND j.substitute_date<? THEN j.substitute_teacher_id ELSE NULL END)`, date, end).
		Joins(`LEFT JOIN teacher_attendances ta ON ta.id=(SELECT MAX(ta2.id) FROM teacher_attendances ta2 WHERE ta2.jadwal_formal_id=j.id AND ta2.user_id=l.user_id AND ta2.date>=? AND ta2.date<? AND ta2.deleted_at IS NULL)`, date, end).
		Joins(`LEFT JOIN (SELECT kelas_id,COUNT(*) AS expected FROM students WHERE deleted_at IS NULL GROUP BY kelas_id) roster ON roster.kelas_id=k.id`).
		Joins(`LEFT JOIN (SELECT a.jadwal_formal_id,COUNT(DISTINCT CASE WHEN s.deleted_at IS NULL AND s.kelas_id=la.kelas_id THEN a.student_id END) AS recorded,COUNT(DISTINCT CASE WHEN s.id IS NULL OR s.deleted_at IS NOT NULL OR s.kelas_id IS NULL OR s.kelas_id<>la.kelas_id THEN a.student_id END) AS outside_roster FROM absensis a JOIN jadwal_formal ja ON ja.id=a.jadwal_formal_id JOIN lesson_kelas_teachers la ON la.id=ja.lesson_kelas_teacher_id LEFT JOIN students s ON s.id=a.student_id WHERE a.deleted_at IS NULL AND a.tanggal>=? AND a.tanggal<? GROUP BY a.jadwal_formal_id) records ON records.jadwal_formal_id=j.id`, date, end).
		Where("j.deleted_at IS NULL AND LOWER(TRIM(j.hari)) IN ?", dayNames)
	return h.finishToday(c, q, p, mode, date, now)
}

func (h *PrincipalDashboardHandler) finishToday(c *fiber.Ctx, q *gorm.DB, p principalPeriod, mode, date string, now time.Time) error {
	if mode == "ramadhan" {
		q = q.Where("LOWER(TRIM(j.type)) IN ('ramadhan','ramadan')")
	} else {
		q = q.Where("j.type IS NULL OR LOWER(TRIM(j.type)) IN ('','normal','formal')")
	}
	if p.classID != 0 {
		q = q.Where("k.id=?", p.classID)
	}
	rows := []principalTodayRow{}
	if err := q.Select(`j.id,k.id AS class_id,k.nama AS class_name,k.tingkat AS level,COALESCE(ls.nama,'Mata pelajaran belum tersedia') AS lesson,COALESCE(u.name,'Guru belum tersedia') AS teacher,COALESCE(su.name,'') AS substitute,j.jam_mulai AS start_time,j.jam_selesai AS end_time,COALESCE(roster.expected,0) AS expected,COALESCE(records.recorded,0) AS recorded,COALESCE(records.outside_roster,0) AS outside_roster,COALESCE(ta.status,'') AS original_status`).Order("j.jam_mulai,k.nama,j.id").Scan(&rows).Error; err != nil {
		return err
	}
	review := 0
	for i := range rows {
		classifyPrincipalSession(&rows[i], now)
		status := strings.ToLower(strings.TrimSpace(rows[i].OriginalStatus))
		if status == "dinas luar" || status == "dinas_luar" {
			rows[i].OriginalStatus = "Dinas"
		}
		if rows[i].Timing == "ended" && (rows[i].StudentState == "empty" || rows[i].StudentState == "partial") {
			review++
		}
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"date": date, "updated_at": now.UTC(), "mode": mode, "calendar_verified": false, "review_count": review, "data": rows})
}
