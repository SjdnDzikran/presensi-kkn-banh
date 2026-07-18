package logbook

import "testing"

func TestLogbookLinkRegexMatchesMultilineAnchor(t *testing.T) {
	html := `<a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_program/abc/def' data-toggle='tooltip' class='xhr dest_subcontent-element' data-placement='top' title='Klik untuk melakukan Pelaksanaan Program.'>
    Pelaksanaan Program ( 20 Juni 2026 00:00  s/d 8 Agustus 2026 23:55 )
</a>`

	m := logbookLinkRe.FindStringSubmatch(html)
	if len(m) < 2 {
		t.Fatal("expected logbook link regex to match multiline anchor")
	}
	if got := m[1]; got != "https://simaster.ugm.ac.id/kkn/kkn/logbook_program/abc/def" {
		t.Fatalf("unexpected href %q", got)
	}
}

func TestExtractTDContentsMatchesMultilineCells(t *testing.T) {
	row := `<tr>
        <td></td>
        <td colspan='5'>
            Penyusunan Materi (26 Juni 2026 19:00 <i>s.d</i> 27 Juni 2026 00:00 WIB) <span class='text-primary font-weight-semibold'>[5 jam]</span>
            <span class="pull-right">
                <span class='label label-danger label-tag'>
                    Belum Presensi
                </span>
            </span>
        </td>
    </tr>`

	tds := extractTDContents(row)
	if len(tds) != 2 {
		t.Fatalf("expected 2 td contents, got %d", len(tds))
	}
}

func TestParseRPPEntriesSeparatesUtamaAndBantu(t *testing.T) {
	html := `<div class="panel">
<span class="panel-title"><b>Program</b> Utama (Sebagai PIC)</span>
<table><tbody>
<tr>
  <td class="text-center">1</td>
  <td><b>Studi literatur</b></td>
  <td>Senin, 22 Juni 2026</td>
  <td>-8.05, 110.63</td>
  <td nowrap class="text-center">
    <a ajaxify='https://simaster.ugm.ac.id/ugmfw/modal/set_modal/Detail Rencana Pelaksanaan Program/kkn/kkn/logbook_program_rpp_detail/abc=/////'>Detail</a>
    <a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_program_rpp_add/x/y/z/w'>Ubah</a>
    <a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/a/b'>Kegiatan</a>
  </td>
</tr>
<tr>
  <td></td>
  <td colspan='4'>
    Studi literatur (22 Juni 2026 08:00 - 14:00 WIB) <span class='text-primary font-weight-semibold'>[6 jam]</span>
    <span class="pull-right"><span class='label label-warning label-tag'>Persetujuan DPL</span></span>
  </td>
</tr>
</tbody></table>
</div>
<div class="panel">
<span class="panel-title"><b>Program</b> Bantu (Sebagai Anggota)</span>
<table><tbody>
<tr>
  <td class="text-center">1</td>
  <td><b>Penyusunan Materi</b></td>
  <td class="text-center"><a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/a/b/c'>Kegiatan</a></td>
  <td>ANDRE ROGASTA PRADESTO TAMBUNAN (518175)</td>
  <td>Jumat, 26 Juni 2026</td>
  <td>-8.05, 110.63</td>
</tr>
<tr>
  <td></td>
  <td colspan='5'>
    Penyusunan Materi (26 Juni 2026 19:00 <i>s.d</i> 27 Juni 2026 00:00 WIB) <span class='text-primary font-weight-semibold'>[5 jam]</span>
    <span class='pull-right'><span class='label label-danger label-tag'>Belum Presensi</span></span>
  </td>
</tr>
</tbody></table>
</div>`

	entries := ParseRPPEntries(html, "Dzikran Azka Sajidan")

	utamaCount := 0
	bantuCount := 0
	for _, e := range entries {
		switch e.Section {
		case SectionUtama:
			utamaCount++
			if e.Title != "Studi literatur" {
				t.Fatalf("UTAMA title mismatch: %q", e.Title)
			}
			if e.Date != "Senin, 22 Juni 2026" {
				t.Fatalf("UTAMA date mismatch: %q", e.Date)
			}
		case SectionBantu:
			bantuCount++
			if e.Title != "Penyusunan Materi" {
				t.Fatalf("BANTU title mismatch: %q", e.Title)
			}
			if e.Date != "Jumat, 26 Juni 2026" {
				t.Fatalf("BANTU date mismatch: %q", e.Date)
			}
		}
	}
	if utamaCount != 1 {
		t.Fatalf("expected 1 UTAMA entry, got %d", utamaCount)
	}
	if bantuCount != 1 {
		t.Fatalf("expected 1 BANTU entry, got %d", bantuCount)
	}
}

func TestParseRPPEntriesCapturesActivePresensiButton(t *testing.T) {
	html := `<div class="panel">
<span class="panel-title"><b>Program</b> Utama (Sebagai PIC)</span>
<table><tbody>
<tr>
  <td class="text-center">1</td>
  <td><b>Studi literatur</b></td>
  <td>Senin, 22 Juni 2026</td>
  <td>-8.05, 110.63</td>
  <td nowrap class="text-center">
    <a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/a/b'>Kegiatan</a>
  </td>
</tr>
<tr>
  <td></td>
  <td colspan='4'>
    Studi literatur (22 Juni 2026 08:00 - 14:00 WIB) <span class='text-primary font-weight-semibold'>[6 jam]</span>
    <span class="pull-right">
      <a rel='async' ajaxify='https://simaster.ugm.ac.id/ugmfw/modal/set_modal/Presensi Kegiatan/kkn/kkn/logbook_kegiatan_presensi/id1/id2/id3/id4/id5/' class='btn btn-primary btn-xs' title='Presensi'>
        <span class='fa fa-check'></span> Presensi
      </a>
    </span>
  </td>
</tr>
</tbody></table>
</div>`

	entries := ParseRPPEntries(html, "Dzikran Azka Sajidan")
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if len(entries[0].SubEntries) != 1 {
		t.Fatalf("expected 1 sub-entry, got %d", len(entries[0].SubEntries))
	}
	sub := entries[0].SubEntries[0]
	if sub.IsAttended {
		t.Fatal("expected entry to be unattended")
	}
	if sub.AttendanceLink == "" {
		t.Fatal("expected active presensi link to be captured")
	}
	if sub.AttendanceLink != "https://simaster.ugm.ac.id/ugmfw/modal/set_modal/Presensi Kegiatan/kkn/kkn/logbook_kegiatan_presensi/id1/id2/id3/id4/id5/" {
		t.Fatalf("unexpected presensi URL: %q", sub.AttendanceLink)
	}
}

func TestParseRPPEntriesNoPresensiLinkForFutureEntry(t *testing.T) {
	html := `<div class="panel">
<span class="panel-title"><b>Program</b> Utama (Sebagai PIC)</span>
<table><tbody>
<tr>
  <td class="text-center">1</td>
  <td><b>Future Activity</b></td>
  <td>Rabu, 29 Juli 2026</td>
  <td>-8.05, 110.63</td>
  <td nowrap class="text-center">
    <a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/a/b'>Kegiatan</a>
  </td>
</tr>
<tr>
  <td></td>
  <td colspan='4'>
    Future Activity (29 Juli 2026 16:00 - 20:00 WIB) <span class='text-primary font-weight-semibold'>[4 jam]</span>
    <span class="pull-right"><span class='label label-danger label-tag'>Belum Presensi</span></span>
  </td>
</tr>
</tbody></table>
</div>`

	entries := ParseRPPEntries(html, "Dzikran Azka Sajidan")
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if len(entries[0].SubEntries) != 1 {
		t.Fatalf("expected 1 sub-entry, got %d", len(entries[0].SubEntries))
	}
	sub := entries[0].SubEntries[0]
	if sub.AttendanceLink != "" {
		t.Fatalf("expected no presensi link for future entry, got %q", sub.AttendanceLink)
	}
	if sub.IsAttended {
		t.Fatal("expected entry to be unattended")
	}
}
