package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// --- PENGATURAN DATABASE ---
const dsn = "root:@tcp(127.0.0.1:3306)/nama_database_anda?parseTime=true"

var db *sql.DB

// Struct untuk menampung data master dari A1GL (VBA Dictionary)
type MasterDataGL struct {
	NamaGL  string
	Tipe    string
	GLInduk string
}

// Struct Akun untuk dropdown
type Akun struct {
	CodeGL string `json:"code_gl"`
	NamaGL string `json:"nama_gl"`
}

// Struct Transaksi untuk laporan
type Transaksi struct {
	Tanggal    string  `json:"tanggal"`
	Keterangan string  `json:"keterangan"`
	Reff       string  `json:"reff"`
	Debit      float64 `json:"debit"`
	Kredit     float64 `json:"kredit"`
	Saldo      float64 `json:"saldo"`
}

// =================================================================================
// FUNGSI UTAMA (MAIN)
// =================================================================================
func main() {
	var err error
	db, err = sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal("Gagal koneksi ke DB:", err)
	}
	defer db.Close()
	if err = db.Ping(); err != nil {
		log.Fatal("Gagal ping DB:", err)
	}
	log.Println("Database berhasil terkoneksi.")

	// --- Rute (Routes) ---

	// 1. Rute Laporan (Frontend)
	fs := http.FileServer(http.Dir("./static"))
	http.Handle("/", fs) // Sajikan index.html

	// 2. Rute Halaman Admin (untuk proses)
	http.HandleFunc("/admin", serveAdminPage)

	// 3. Rute API
	http.HandleFunc("/api/akun-list", handleGetAkun)        // API untuk dropdown
	http.HandleFunc("/api/buku-besar", handleGetBukuBesar)  // API untuk laporan
	http.HandleFunc("/api/proses-saldo", handleProsesSaldo) // API untuk tombol proses

	// --- Jalankan Server ---
	log.Println("Server berjalan di http://localhost:8080")
	log.Println("Buka http://localhost:8080 untuk Laporan")
	log.Println("Buka http://localhost:8080/admin untuk Proses Saldo Awal")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal("Server gagal berjalan:", err)
	}
}

// =================================================================================
// HANDLER HALAMAN (HTML)
// =================================================================================

// serveAdminPage: Menyajikan halaman HTML untuk tombol proses Saldo Awal
func serveAdminPage(w http.ResponseWriter, r *http.Request) {
	html := `
	<!DOCTYPE html><html lang="id"><head><title>Admin Proses</title>
	<link href="https://cdn.jsdelivr.net/npm/bootstrap@5.3.3/dist/css/bootstrap.min.css" rel="stylesheet">
	</head><body class="p-4">
	<div class="container card p-4">
		<h2>Panel Admin Pengolahan Data</h2>
		<p>Gunakan tombol ini untuk memproses data mentah dari <strong>glbal</strong> dan <strong>a1gl</strong> menjadi data matang di <strong>tabel_saldo_awal</strong>.
		<br><small>Proses ini akan MENGHAPUS data lama di 'tabel_saldo_awal' dan mengisinya dengan data baru.</small></p>
		<hr>
		<button id="btnProses" class="btn btn-danger btn-lg">Proses Saldo Awal Sekarang</button>
		<hr>
		<a href="/" class="btn btn-primary">Kembali ke Laporan</a>
		<div id="hasil" class="alert alert-info mt-3" style="display:none;"></div>
	</div>
	<script>
		document.getElementById('btnProses').addEventListener('click', () => {
			const btn = document.getElementById('btnProses');
			const hasil = document.getElementById('hasil');
			btn.disabled = true;
			btn.textContent = 'Memproses...';
			hasil.style.display = 'block';
			hasil.className = 'alert alert-info';
			hasil.textContent = 'Mengambil data dari a1gl dan glbal...';

			fetch('/api/proses-saldo', { method: 'POST' })
				.then(response => response.json())
				.then(data => {
					if(data.error) {
						hasil.className = 'alert alert-danger';
						hasil.textContent = 'Error: ' + data.error;
					} else {
						hasil.className = 'alert alert-success';
						hasil.textContent = 'Sukses! ' + data.message;
					}
					btn.disabled = false;
					btn.textContent = 'Proses Saldo Awal Sekarang';
				})
				.catch(err => {
					hasil.className = 'alert alert-danger';
					hasil.textContent = 'Error: ' + err.message;
					btn.disabled = false;
					btn.textContent = 'Proses Saldo Awal Sekarang';
				});
		});
	</script>
	</body></html>
	`
	fmt.Fprint(w, html)
}

// =================================================================================
// HANDLER API (JSON)
// =================================================================================

// handleGetAkun: Mengambil daftar akun unik dari tabel A1GL (Master)
func handleGetAkun(w http.ResponseWriter, r *http.Request) {
	// Asumsi kolom Anda adalah GLCODE dan GLNAME
	rows, err := db.Query("SELECT DISTINCT GLCODE, GLNAME FROM a1gl WHERE GLNAME IS NOT NULL AND GLNAME != '' ORDER BY GLCODE")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var akunList []Akun
	for rows.Next() {
		var akun Akun
		if err := rows.Scan(&akun.CodeGL, &akun.NamaGL); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		akunList = append(akunList, akun)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(akunList)
}

// handleProsesSaldo: (LOGIKA VBA ANDA) Membaca a1gl + glbal, menulis ke tabel_saldo_awal
func handleProsesSaldo(w http.ResponseWriter, r *http.Request) {
	// --- LANGKAH 1: Baca A1GL ke memori (VBA Dictionary) ---
	dictGLMaster := make(map[string]MasterDataGL)
	rowsMaster, err := db.Query("SELECT GLCODE, GLNAME, GLACTY, GLGLIN FROM a1gl")
	if err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal membaca a1gl: " + err.Error()})
		return
	}
	defer rowsMaster.Close()

	for rowsMaster.Next() {
		var code, name, acty, glin sql.NullString
		if err := rowsMaster.Scan(&code, &name, &acty, &glin); err != nil {
			jsonResponse(w, 500, map[string]string{"error": "Gagal scan a1gl: " + err.Error()})
			return
		}
		if code.Valid {
			dictGLMaster[code.String] = MasterDataGL{
				NamaGL:  name.String,
				Tipe:    acty.String,
				GLInduk: glin.String,
			}
		}
	}
	log.Printf("Berhasil memuat %d master akun dari a1gl", len(dictGLMaster))

	// --- LANGKAH 2: Mulai Transaksi Database ---
	tx, err := db.Begin()
	if err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal memulai transaksi: " + err.Error()})
		return
	}
	defer tx.Rollback() // Rollback jika ada error

	// --- LANGKAH 3: Hapus data Saldo Awal lama ---
	if _, err := tx.Exec("TRUNCATE TABLE tabel_saldo_awal"); err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal TRUNCATE tabel_saldo_awal: " + err.Error()})
		return
	}
	log.Println("Berhasil TRUNCATE tabel_saldo_awal")

	// --- LANGKAH 4: Siapkan statement INSERT ---
	stmt, err := tx.Prepare(`
		INSERT INTO tabel_saldo_awal 
		(cabang, code_gl, gl, gl_induk, tgl_trans, nominal, user, reff, keterangan) 
		VALUES (?, ?, ?, ?, ?, ?, 'SALDO', 'SALDO AWAL', '')
	`)
	if err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal siapkan SQL INSERT: " + err.Error()})
		return
	}
	defer stmt.Close()

	// --- LANGKAH 5: Baca glbal, proses, dan INSERT ---
	// (GABRCO=idx 2), (GAGLCO=idx 3), (GAYYMM=idx 7), (GAAMBL=idx 8)
	rowsSaldo, err := db.Query("SELECT GABRCO, GAGLCO, GAYYMM, GAAMBL FROM glbal")
	if err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal membaca glbal: " + err.Error()})
		return
	}
	defer rowsSaldo.Close()

	barisDisimpan := 0
	for rowsSaldo.Next() {
		var cabang, glCode, yyyymm, saldoStr sql.NullString
		if err := rowsSaldo.Scan(&cabang, &glCode, &yyyymm, &saldoStr); err != nil {
			jsonResponse(w, 500, map[string]string{"error": "Gagal scan glbal: " + err.Error()})
			return
		}

		if !glCode.Valid || !saldoStr.Valid {
			continue
		}

		masterData, ok := dictGLMaster[glCode.String]
		saldoToday, _ := strconv.ParseFloat(saldoStr.String, 64)

		// === Ini adalah LOGIKA FILTER VBA ===
		// If tipe = "D" And saldoToday <> 0 Then
		if ok && masterData.Tipe == "D" && saldoToday != 0 {
			// Konversi yyyymm ke tanggal akhir bulan
			var tglSQL interface{}
			if yyyymm.Valid && len(yyyymm.String) == 6 {
				year, _ := strconv.Atoi(yyyymm.String[:4])
				month, _ := strconv.Atoi(yyyymm.String[4:])
				if year > 1900 && month > 0 && month <= 12 {
					tgl := time.Date(year, time.Month(month)+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
					tglSQL = tgl.Format("2006-01-02")
				}
			}

			// Masukkan ke DB
			_, err = stmt.Exec(
				cabang.String,
				glCode.String,
				masterData.NamaGL,
				masterData.GLInduk,
				tglSQL,
				saldoToday,
			)
			if err != nil {
				jsonResponse(w, 500, map[string]string{"error": "Gagal insert ke tabel_saldo_awal: " + err.Error()})
				return
			}
			barisDisimpan++
		}
	} // Akhir loop glbal

	// --- LANGKAH 6: Commit Transaksi ---
	if err := tx.Commit(); err != nil {
		jsonResponse(w, 500, map[string]string{"error": "Gagal commit transaksi: " + err.Error()})
		return
	}

	log.Printf("Berhasil memproses dan menyimpan %d baris saldo awal.", barisDisimpan)
	jsonResponse(w, 200, map[string]string{"message": fmt.Sprintf("Berhasil memproses dan menyimpan %d baris saldo awal.", barisDisimpan)})
}

// handleGetBukuBesar: (LOGIKA LAPORAN) Menggabungkan 2 tabel
func handleGetBukuBesar(w http.ResponseWriter, r *http.Request) {
	kodeAkun := r.URL.Query().Get("akun")
	tglMulai := r.URL.Query().Get("tgl_mulai")
	tglAkhir := r.URL.Query().Get("tgl_akhir")
	if kodeAkun == "" || tglMulai == "" || tglAkhir == "" {
		http.Error(w, "Parameter 'akun', 'tgl_mulai', dan 'tgl_akhir' dibutuhkan", http.StatusBadRequest)
		return
	}

	// 1. Hitung Saldo Awal (Gabungan 2 tabel)
	var saldoAwalGabungan float64

	// Saldo dari tabel saldo_awal
	var saldo1 sql.NullFloat64
	err := db.QueryRow(
		"SELECT SUM(nominal) FROM tabel_saldo_awal WHERE code_gl = ? AND tgl_trans < ?",
		kodeAkun, tglMulai).Scan(&saldo1)
	if err != nil {
		http.Error(w, "Error hitung saldo 1: "+err.Error(), 500)
		return
	}
	if saldo1.Valid {
		saldoAwalGabungan += saldo1.Float64
	}

	// Saldo dari tabel transaksi_harian
	var saldo2 sql.NullFloat64
	err = db.QueryRow(
		"SELECT SUM(nominal) FROM tabel_transaksi_harian WHERE code_gl = ? AND tgl_trans < ?",
		kodeAkun, tglMulai).Scan(&saldo2)
	if err != nil {
		http.Error(w, "Error hitung saldo 2: "+err.Error(), 500)
		return
	}
	if saldo2.Valid {
		saldoAwalGabungan += saldo2.Float64
	}

	saldoBerjalan := saldoAwalGabungan

	// 2. Ambil Transaksi (Gabungan 2 tabel menggunakan UNION)
	query := `
		(SELECT tgl_trans, keterangan, reff, nominal FROM tabel_saldo_awal
		 WHERE code_gl = ? AND tgl_trans BETWEEN ? AND ?)
		UNION ALL
		(SELECT tgl_trans, keterangan, reff, nominal FROM tabel_transaksi_harian
		 WHERE code_gl = ? AND tgl_trans BETWEEN ? AND ?)
		ORDER BY tgl_trans
	`
	rows, err := db.Query(query, kodeAkun, tglMulai, tglAkhir, kodeAkun, tglMulai, tglAkhir)
	if err != nil {
		http.Error(w, "Error query UNION: "+err.Error(), 500)
		return
	}
	defer rows.Close()

	// --- INI ADALAH LOGIKA "PENGOLAHAN" LAPORAN ---
	var hasilLaporan []Transaksi

	// Tambahkan baris Saldo Awal
	hasilLaporan = append(hasilLaporan, Transaksi{
		Tanggal:    tglMulai,
		Keterangan: "SALDO AWAL",
		Reff:       "-",
		Debit:      0,
		Kredit:     0,
		Saldo:      saldoBerjalan,
	})

	// Loop transaksi gabungan
	for rows.Next() {
		var tglSQL time.Time
		var keterangan, reff sql.NullString
		var nominal float64

		if err := rows.Scan(&tglSQL, &keterangan, &reff, &nominal); err != nil {
			http.Error(w, "Error scan UNION: "+err.Error(), 500)
			return
		}

		saldoBerjalan += nominal
		debit, kredit := 0.0, 0.0
		if nominal > 0 {
			debit = nominal
		} else {
			kredit = -nominal // Ubah jadi positif
		}

		hasilLaporan = append(hasilLaporan, Transaksi{
			Tanggal:    tglSQL.Format("2006-01-02"),
			Keterangan: keterangan.String,
			Reff:       reff.String,
			Debit:      debit,
			Kredit:     kredit,
			Saldo:      saldoBerjalan,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(hasilLaporan)
}

// Fungsi bantu untuk response JSON
func jsonResponse(w http.ResponseWriter, code int, payload interface{}) {
	response, _ := json.Marshal(payload)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(response)
}
