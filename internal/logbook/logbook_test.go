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

func TestMatchesOwnerNameIgnoresCaseAndNIM(t *testing.T) {
	if !matchesOwnerName("DZIKRAN AZKA SAJIDAN (518999)", "Dzikran Azka Sajidan") {
		t.Fatal("expected owner name to match ignoring case and NIM suffix")
	}
	if matchesOwnerName("ANDRE ROGASTA PRADESTO TAMBUNAN (518175)", "Dzikran Azka Sajidan") {
		t.Fatal("expected different owner name not to match")
	}
}

func TestParseRPPEntriesFiltersToOwner(t *testing.T) {
	html := `<table><tbody>
<tr>
  <td class="text-center">1</td>
  <td><b>Penyusunan Materi</b></td>
  <td class="text-center"><a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/a/b/c' class='btn btn-primary btn-sm'>Kegiatan</a></td>
  <td>DZIKRAN AZKA SAJIDAN (518999)</td>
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
<tr>
  <td class="text-center">2</td>
  <td><b>Pelaksanaan Kegiatan 1</b></td>
  <td class="text-center"><a href='https://simaster.ugm.ac.id/kkn/kkn/logbook_kegiatan/x/y/z' class='btn btn-primary btn-sm'>Kegiatan</a></td>
  <td>ANDRE ROGASTA PRADESTO TAMBUNAN (518175)</td>
  <td>Sabtu, 4 Juli 2026</td>
  <td>-8.05, 110.63</td>
</tr>
<tr>
  <td></td>
  <td colspan='5'>
    Pelaksanaan Kegiatan 1 (4 Juli 2026 15:00 - 20:00 WIB) <span class='text-primary font-weight-semibold'>[5 jam]</span>
    <span class='pull-right'><span class='label label-success label-tag'>Sudah Presensi (04/07/2026 17:27)</span></span>
  </td>
</tr>
</tbody></table>`

	entries := parseRPPEntries(html, "Dzikran Azka Sajidan")
	if len(entries) != 1 {
		t.Fatalf("expected 1 filtered entry, got %d", len(entries))
	}
	if entries[0].Title != "Penyusunan Materi" {
		t.Fatalf("unexpected entry title %q", entries[0].Title)
	}
	if len(entries[0].SubEntries) != 1 {
		t.Fatalf("expected 1 sub entry, got %d", len(entries[0].SubEntries))
	}
	if entries[0].SubEntries[0].IsAttended {
		t.Fatal("expected filtered sub entry to remain unattended")
	}
}
