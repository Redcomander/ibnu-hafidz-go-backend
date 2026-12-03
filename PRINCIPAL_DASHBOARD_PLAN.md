# Dashboard Kepala Sekolah — seluruh sekolah formal

## Tujuan dan batas

Modul web terintegrasi, baca saja, untuk semua kelas formal. Tidak mencakup Diniyyah, Halaqoh, laundry, atau keuangan. Data produksi tidak diubah oleh dashboard. Backend Go, frontend Vue, tema hijau–emas dengan dark mode, grafik lazy-loaded dan rincian paginasi. Desain acuan Google Stitch: project `7652468078825302639`, screen `3f7ad935cd44440b8d87df5eaafc9620`. Angka contoh Stitch tidak dipakai sebagai data aplikasi.

## Tahapan

| Tahap | Hasil | Status |
| --- | --- | --- |
| 1. Pemetaan sumber | Peta induk Graphify menghubungkan backend, web, Flutter, permission, API, dan sumber absensi | Dikerjakan pada rilis awal |
| 2. Ringkasan formal | API read-only summary dan rincian santri; validasi filter dan permission khusus | Implementasi awal |
| 3. UI pimpinan | Filter bulan/kelas, statistik, grafik tren, status guru, perbandingan dan rincian kelas; dark/mobile/error/empty states | Implementasi awal |
| 4. Aktivasi dan validasi lapangan | Buat permission/role melalui pengaturan yang ada, cocokkan sampel rekap di staging, ukur query pada MariaDB dan volume aktual | Menunggu deployment dan akses data hosting |
| 5. Kelengkapan jadwal | Kalender sekolah/libur, jadwal normal/Ramadhan efektif, target santri per sesi, guru pengganti dan snapshot historis; pisahkan belum dimulai/belum diisi/tidak berlaku | Berikutnya; belum diimplementasikan |
| 6. Pendampingan dan laporan | Pencarian per status lintas kelas, ambang peringatan yang disepakati, catatan tindak lanjut, PDF/Excel dan permission terpisah | Berikutnya; belum diimplementasikan |

## Sumber dan makna angka

- `absensis` → `jadwal_formal` → `lesson_kelas_teachers` → `kelas`. Agregasi memakai kelas jadwal, bukan kelas santri saat ini. Filter periode memakai tanggal awal inklusif, akhir bulan berikutnya eksklusif, Asia/Jakarta. Baris soft-delete absensi dikecualikan. Jadwal/penugasan/kelas yang diarsipkan tetap dapat menjelaskan catatan historis selama relasinya masih ada.
- Santri terdaftar: santri tidak dihapus dalam kelas tidak dihapus saat ini, bukan klaim santri aktif pada periode historis. Guru penugasan: pengguna unik tidak dihapus dengan penugasan kelas formal tidak dihapus saat ini.
- Hadir/izin/sakit dinormalisasi huruf dan spasi. `alpa`, `alpha`, `tidak_hadir` disatukan tanpa menulis ulang data. Dinas/Dinas Luar disatukan. Total mencakup semua status tercatat; status tidak dikenal tidak diubah menjadi hadir/alpha.
- Persentase hadir = hadir / seluruh catatan absensi. Ini kejadian siswa-sesi, bukan orang unik/hari dan bukan persentase pemenuhan seluruh jadwal wajib.
- Guru: hanya `teacher_attendances` dengan jadwal formal; status guru asli. Penugasan pengganti bukan bukti kehadiran pengganti dan belum dihitung sebagai pemenuhan sesi.
- Tidak ada record tidak berarti alpha. Absensi offline yang belum terkirim belum masuk. Hari tanpa catatan tidak dijadikan angka nol pada grafik.
- Label historis mengikuti relasi jadwal yang masih tersedia; perubahan assignment lama atau hard-delete dapat mengubah pengelompokan. Snapshot dan aturan historis perlu diselesaikan sebelum laporan resmi.
- Ringkasan query dijalankan berurutan; data yang masuk bersamaan dapat menyebabkan selisih sesaat antarkartu/grafik. Belum ada cache maupun klaim snapshot transaksional tunggal.

## API dan akses

- `GET /api/principal-dashboard/summary?month=2026-12&class_id=1`
- `GET /api/principal-dashboard/students?month=2026-12&class_id=1&search=Ahmad&page=1`
- Permission wajib: `principal_dashboard.view`. Role kepala sekolah tidak diberikan akses admin atau `dashboard.view` sebagai pengganti. User hanya dengan permission kepala sekolah diarahkan ke modul ini ketika masuk melalui dashboard umum.
- Route web `/dashboard/kepala-sekolah`. Semua kelas formal termasuk dalam cakupan yang disetujui; tidak ada klaim pembatasan unit per kepala sekolah pada rilis ini.
- Tidak memanggil endpoint daftar santri umum dan tidak mengekspos NIK, alamat, kontak keluarga, foto, atau dokumen. Rincian hanya ID, nama, dan hitungan status; 20 hasil per halaman. Tidak ada endpoint tulis.

## Aktivasi hosting

1. Deploy backend dan frontend bersama. Pertahankan proxy API produksi. Tidak ada migrasi schema baru untuk tahap ini.
2. Melalui Manajemen Permission, buat `principal_dashboard.view` (kategori Kepala Sekolah).
3. Buat/pilih role `kepala_sekolah`, berikan permission tersebut, lalu pasangkan ke akun yang berwenang. Berikan permission secara eksplisit juga kepada akun admin penguji bila perlu; nama role saja bukan pengganti permission.
4. Login ulang untuk memperbarui session permission. Buka `/dashboard/kepala-sekolah`.
5. Cocokkan ringkasan dan rincian kelas pada sampel bulan dengan rekap sumber. Uji akun tanpa permission harus mendapat 403 melalui API.
6. Kalender dan aturan periode/aktif sekolah belum dibuktikan oleh kode. Jangan menganggap hasil rilis awal sebagai penilaian otomatis kedisiplinan atau kelengkapan seluruh jadwal.

## Verifikasi dan Graphify

Tes backend: pemetaan alpa/alpha, batas bulan, soft delete, jadwal arsip, hanya formal, guru unik dan Dinas, rincian/search, validasi filter dan permission. Tes web: akses khusus kepala sekolah, filter, grafik/rincian, error/retry, empty, dark/mobile, respons usang dibatalkan. Staging MariaDB/performance tetap diperlukan.

Peta lokal induk: `../project-graphs/ibnu-hafidz/graphify-out/graph.html`. Script `../project-graphs/build_ibnu_parent.py` menggabungkan snapshot tanpa LLM dan menambahkan hubungan lintas proyek yang diverifikasi dari kode. Flutter hanya dicakup sebagai bagian ekosistem; tidak dimodifikasi untuk dashboard ini. Graphify adalah peta arsitektur pengembangan, bukan dependensi runtime dashboard.
