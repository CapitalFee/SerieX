package pages

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
)

// info is the document information written into the file.
type info struct {
	title, subject, author, keywords string
	created                          time.Time
}

// Object numbers. Pages follow, two objects each (the page and its content).
const (
	objCatalog = iota + 1
	objPages
	objResources
	objFontRegular
	objFontBold
	objDescRegular
	objDescBold
	objStampGS
	objInfo
	objFirstPage
)

// writePDF writes the pages as a PDF 1.7 file: one resource dictionary shared by every page (the two
// fonts and the stamp's transparency), a compressed content stream per page, and the document
// information.
func writePDF(in info, pages []*pageOut) ([]byte, error) {
	w := &pdfWriter{offsets: map[int]int{}}
	w.buf.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")

	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", objFirstPage+2*i)
	}
	w.object(objCatalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /Lang (en-US) /ViewerPreferences << /DisplayDocTitle true >> >>",
		objPages))
	w.object(objPages, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	w.object(objResources, fmt.Sprintf("<< /Font << /%s %d 0 R /%s %d 0 R >> /ExtGState << /GS1 %d 0 R >> /ProcSet [/PDF /Text] >>",
		regular.res, objFontRegular, bold.res, objFontBold, objStampGS))
	w.font(objFontRegular, objDescRegular, regular)
	w.font(objFontBold, objDescBold, bold)
	w.object(objStampGS, "<< /Type /ExtGState /ca 0.18 /CA 0.35 >>")

	d := []string{"/Creator " + textString("SerieX Tax"), "/Producer " + textString("SerieX Tax")}
	add := func(key, v string) {
		if v != "" {
			d = append(d, "/"+key+" "+textString(v))
		}
	}
	add("Title", in.title)
	add("Subject", in.subject)
	add("Author", in.author)
	add("Keywords", in.keywords)
	date := pdfDate(in.created)
	d = append(d, "/CreationDate ("+date+")", "/ModDate ("+date+")")
	w.object(objInfo, "<< "+strings.Join(d, " ")+" >>")

	for i, p := range pages {
		pn := objFirstPage + 2*i
		w.object(pn, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %d 0 R /Contents %d 0 R >>",
			objPages, num(PageWidth), num(PageHeight), objResources, pn+1))
		if err := w.stream(pn+1, p.ops.Bytes()); err != nil {
			return nil, err
		}
	}

	size := objFirstPage + 2*len(pages)
	id := md5.Sum(w.buf.Bytes())
	xref := w.buf.Len()
	fmt.Fprintf(&w.buf, "xref\n0 %d\n0000000000 65535 f \n", size)
	for n := 1; n < size; n++ {
		fmt.Fprintf(&w.buf, "%010d 00000 n \n", w.offsets[n])
	}
	fmt.Fprintf(&w.buf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R /ID [<%x> <%x>] >>\nstartxref\n%d\n%%%%EOF\n",
		size, objCatalog, objInfo, id, id, xref)
	return w.buf.Bytes(), nil
}

type pdfWriter struct {
	buf     bytes.Buffer
	offsets map[int]int
}

func (w *pdfWriter) object(n int, body string) {
	w.offsets[n] = w.buf.Len()
	fmt.Fprintf(&w.buf, "%d 0 obj\n%s\nendobj\n", n, body)
}

func (w *pdfWriter) stream(n int, data []byte) error {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write(data); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	w.offsets[n] = w.buf.Len()
	fmt.Fprintf(&w.buf, "%d 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", n, z.Len())
	w.buf.Write(z.Bytes())
	w.buf.WriteString("\nendstream\nendobj\n")
	return nil
}

// font writes a standard font with its widths and descriptor, as PDF 1.5 and later ask, so every
// viewer spaces the text exactly as it was measured.
func (w *pdfWriter) font(n, desc int, f *face) {
	var ws strings.Builder
	for c := 0x20; c <= 0xFF; c++ {
		if c > 0x20 {
			if c%16 == 0 {
				ws.WriteByte('\n')
			} else {
				ws.WriteByte(' ')
			}
		}
		fmt.Fprintf(&ws, "%d", f.widths[c])
	}
	w.object(n, fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 255\n/Widths [%s]\n/FontDescriptor %d 0 R >>",
		f.name, ws.String(), desc))
	w.object(desc, fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 32 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /XHeight %d /StemV %d /StemH %d >>",
		f.name, f.bbox[0], f.bbox[1], f.bbox[2], f.bbox[3], ascent, descent, capHeight, f.xHeight, f.stemV, f.stemH))
}

// textString writes a PDF text string: a literal for printable ASCII, else UTF-16 with a byte order
// mark, so the document information keeps every character as typed.
func textString(s string) string {
	ascii := true
	for _, r := range s {
		if r < 0x20 || r > 0x7E {
			ascii = false
			break
		}
	}
	if ascii {
		r := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`)
		return "(" + r.Replace(s) + ")"
	}
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

// pdfDate formats a time as a PDF date, D:YYYYMMDDHHmmSS with the offset from UTC.
func pdfDate(t time.Time) string {
	s := "D:" + t.Format("20060102150405")
	_, off := t.Zone()
	if off == 0 {
		return s + "Z"
	}
	sign := byte('+')
	if off < 0 {
		sign, off = '-', -off
	}
	return fmt.Sprintf("%s%c%02d'%02d'", s, sign, off/3600, off%3600/60)
}
