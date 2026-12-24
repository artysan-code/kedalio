package docs

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// bounded runs f and fails when it takes 20 s or holds 200 MB more than was held before it. Each case takes well under
// 2 s on an idle machine; the rest is room for one busy with other packages' tests.
func bounded(t *testing.T, f func()) {
	t.Helper()
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	before, peak := m.HeapAlloc, m.HeapAlloc
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				runtime.ReadMemStats(&m)
				peak = max(peak, m.HeapAlloc)
			}
		}
	}()
	start := time.Now()
	f()
	took := time.Since(start)
	close(stop)
	<-done
	runtime.ReadMemStats(&m)
	peak = max(peak, m.HeapAlloc)
	held := (peak - min(peak, before)) >> 20
	t.Logf("took %s, held %d MB", took.Round(time.Millisecond), held)
	if took > 20*time.Second*slow {
		t.Errorf("took %s", took)
	}
	if held >= 200 {
		t.Errorf("held %d MB", held)
	}
}

// refused fails unless err is a refusal that names the limit.
func refused(t *testing.T, err error, word string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), word) {
		t.Errorf("want a refusal about %q, got %v", word, err)
	}
}

func zipOf(files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, _ := w.Create(name)
		io.WriteString(f, body)
	}
	w.Close()
	return b.Bytes()
}

func oneSheet(workbook, shared, sheet string) []byte {
	return zipOf(map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/s.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       shared,
		"xl/worksheets/s.xml":        sheet,
	})
}

const sheetTag = `<sheet name="a" r:id="rId1"/>`

func TestAWorkbookCannotExpandPastTheTextLimit(t *testing.T) {
	for name, data := range map[string][]byte{
		"a shared string in every cell": oneSheet(sheetTag, "<si><t>"+strings.Repeat("a", 100_000)+"</t></si>",
			strings.Repeat(`<row><c t="s"><v>0</v></c></row>`, 2000)),
		"a shared string across one row": oneSheet(sheetTag, "<si><t>"+strings.Repeat("a", 100_000)+"</t></si>",
			"<row>"+strings.Repeat(`<c t="s"><v>0</v></c>`, 16000)+"</row>"),
		"rows padded to the last column": oneSheet(sheetTag, "", strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, 2000)),
	} {
		t.Run(name, func(t *testing.T) {
			bounded(t, func() {
				_, err := SheetSections(data)
				refused(t, err, "MB of text")
			})
		})
	}
}

func TestAWorkbookReadsEachSheetOnceAndOnlySoManySheets(t *testing.T) {
	rows := strings.Repeat(`<row/>`, 100_000)
	bounded(t, func() {
		if _, err := SheetSections(oneSheet(strings.Repeat(sheetTag, 1000), "", rows)); err != nil {
			t.Error(err)
		}
	})
	bounded(t, func() {
		_, err := SheetSections(oneSheet(strings.Repeat(sheetTag, 1001), "", rows))
		refused(t, err, "sheets")
	})
}

// pdfOf is a PDF holding the given objects, the first one its catalog.
func pdfOf(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var off []int
	for i, o := range objs {
		off = append(off, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range off {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

// packed is a stream object: head, then unit n times, then tail, deflated and, for ascii, written in base 85.
func packed(ascii bool, head, unit string, n int, tail string) string {
	var out bytes.Buffer
	var sink io.WriteCloser = nopClose{&out}
	filter := "/FlateDecode"
	if ascii {
		sink, filter = ascii85.NewEncoder(&out), "[/ASCII85Decode /FlateDecode]"
	}
	z := zlib.NewWriter(sink)
	io.WriteString(z, head)
	for range n {
		io.WriteString(z, unit)
	}
	io.WriteString(z, tail)
	z.Close()
	sink.Close()
	if ascii {
		out.WriteString("~>")
	}
	return fmt.Sprintf("<< /Length %d /Filter %s >>\nstream\n%s\nendstream", out.Len(), filter, out.String())
}

type nopClose struct{ io.Writer }

func (nopClose) Close() error { return nil }

// pdfPages is a PDF of n pages that all show the same content stream.
func pdfPages(n int, content string) []byte {
	return pdfOf("<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Repeat("3 0 R ", n), n),
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>", content,
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
}

func TestAPDFPageCannotExpandPastItsLimits(t *testing.T) {
	line := "(" + strings.Repeat("a", 60) + ") Tj\n"
	for name, c := range map[string]struct {
		data []byte
		word string
	}{
		"a stream that inflates to 50 MB": {pdfPages(1, packed(true, "BT /F1 12 Tf ", line, 50<<20/len(line), "ET")), "MB"},
		"a string shown over and over": {pdfPages(1, packed(false, "1 dict begin /x ("+strings.Repeat("a", 30_000)+") def BT ",
			"x Tj ", 3000, "ET end")), "MB"},
		"one huge string": {pdfPages(1, packed(false, "BT (", "a", 200_000, ") Tj ET")), "MB"},
		"20 pages that share a stream with no text": {pdfPages(20, packed(false, "", "0 0 m\n", 7<<20/6, "")), "MB"},
		"a page of operands and no operator":        {pdfPages(1, packed(false, "", "0 ", 20<<20/2, "")), "MB"},
	} {
		t.Run(name, func(t *testing.T) {
			bounded(t, func() {
				_, err := PDFSections(c.data)
				refused(t, err, c.word)
			})
		})
	}
}

func TestHiddenTitlesAreSkippedInLinearTime(t *testing.T) {
	page := "<html><body><p>seen</p><div hidden>" + strings.Repeat("<title></title>", 80_000)
	bounded(t, func() {
		if _, text := HTMLText(page); text != "seen" {
			t.Errorf("text %q", text)
		}
	})
}

func TestEveryFormatIsRefusedPastTheTextLimit(t *testing.T) {
	big := strings.Repeat("word ", 9<<20/5)
	for name, file := range map[string]File{
		"text": {Name: "a.txt", Bytes: []byte(big)},
		"html": {Name: "a.html", Bytes: []byte("<html><body>" + big)},
		"a code block repeated by its markers": {Name: "a.html", Bytes: []byte("<html><pre>" + strings.Repeat("a", 100_000) + "</pre>" +
			strings.Repeat("\uE0000\uE000 ", 3000))},
		"csv": {Name: "a.csv", Bytes: []byte("a,b\n" + strings.Repeat(strings.Repeat(",", 1000)+"x\n", 4000))},
	} {
		t.Run(name, func(t *testing.T) {
			bounded(t, func() {
				_, err := (&Fetcher{}).Prepare(ctx, Source{File: &file})
				refused(t, err, "MB of text")
			})
		})
	}
}

func TestTextUpToTheLimitIsReadAsItIs(t *testing.T) {
	text := strings.Repeat("a", 8<<20)
	got, err := (&Fetcher{}).Prepare(ctx, Source{File: &File{Name: "a.txt", Bytes: []byte(text)}})
	if err != nil || len(got.Sections) != 1 || got.Sections[0].Text != text {
		t.Fatalf("%v", err)
	}
}

func TestReadingADocumentStopsAtItsDeadline(t *testing.T) {
	was := extractTimeout
	t.Cleanup(func() { extractTimeout = was })
	extractTimeout = time.Nanosecond
	for name, file := range map[string]File{
		"pdf":  {Name: "a.pdf", Bytes: miniPDF("one")},
		"xlsx": {Name: "a.xlsx", Bytes: xlsx(t)},
		"html": {Name: "a.html", Bytes: []byte("<html><body><p>one</p>")},
		"csv":  {Name: "a.csv", Bytes: []byte("a,b\n")},
	} {
		_, err := (&Fetcher{}).Prepare(ctx, Source{File: &file})
		if err == nil || !strings.Contains(err.Error(), "too long") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
