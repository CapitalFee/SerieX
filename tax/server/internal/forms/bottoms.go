package forms

// lowestMark is the lowest printed mark (text or line) of every page of every embedded blank form,
// in points above the bottom edge of the page, by revision ID and form page (index 0 is page 1; an
// IRS cover sheet is not counted). The margin note goes 20 points above the bottom edge where the
// page leaves room for it, else as high as the page allows (stamp.go). The values were measured by
// rendering each page with poppler at 144 dots per inch; TestLowestMarks measures them again and
// fails when a form changes, so a new revision gets its row in the same change.
var lowestMark = map[string][]float64{
	"f1040/2025":       {18.5, 24.5},
	"f1040/2026dft":    {18.5, 17.5},
	"f1040es/2025":     {30.5, 29, 29, 29, 29, 29, 29, 26, 38, 27.5, 27.5, 39.5},
	"f1040es/2026":     {30.5, 29, 29, 29, 29, 29, 29, 29, 29, 29, 29, 38, 38, 27.5, 27.5, 39.5},
	"f1040s1/2025":     {103, 229},
	"f1040s1/2026dft":  {103, 229},
	"f1040s1a/2025":    {25, 277},
	"f1040s1a/2026dft": {31, 313, 163},
	"f1040s2/2025":     {43, 187},
	"f1040s2/2026dft":  {37, 337},
	"f1040s3/2025":     {169},
	"f1040s3/2026dft":  {145},
	"f1040s8/2025":     {271, 301},
	"f1040s8/2026dft":  {271, 301},
	"f1040sa/2025":     {24.5},
	"f1040sa/2026dft":  {78.5, 163},
	"f1040sb/2025":     {25},
	"f1040sb/2026dft":  {25},
	"f1040sc/2025":     {37, 25},
	"f1040sc/2026":     {25, 37},
	"f1040sd/2025":     {37, 217},
	"f1040sd/2026dft":  {37, 217},
	"f1040sse/2025":    {205, 559},
	"f1040sse/2026dft": {205, 559},
	"f1040v/2025":      {25, 147.5},
	"f1040v/2026dft":   {25, 104.5},
	"f2210/2025":       {49, 289.5, 25.5},
	"f2210/2026dft":    {49, 289.5, 25.5},
	"f2441/2025":       {24.5, 168.5},
	"f2441/2026dft":    {36.5, 168.5},
	"f4868/2025":       {24.5, 234, 206, 189.5},
	"f4868/2026dft":    {24.5, 234, 170, 189.5},
	"f5329/2025":       {25, 217.5, 493.5},
	"f5329/2026dft":    {13, 217.5, 325.5},
	"f6251/2025":       {24.5, 48.5},
	"f6251/2026dft":    {24.5, 48.5},
	"f8283/2025":       {42.5, 24.5},
	"f8606/2025":       {85, 109},
	"f8606/2026dft":    {85, 109},
	"f8863/2025":       {132.5, 72.5},
	"f8863/2026dft":    {107.5, 72.5},
	"f8880/2025":       {157.5, 39},
	"f8880/2026dft":    {157.5, 48},
	"f8889/2025":       {84.5},
	"f8889/2026dft":    {84.5},
	"f8949/2025":       {37, 73.5},
	"f8949/2026dft":    {37, 73.5},
	"f8959/2025":       {61.5},
	"f8959/2026dft":    {73.5},
	"f8960/2025":       {84.5},
	"f8960/2026dft":    {72.5},
	"f8995/2025":       {169},
	"f8995/2026dft":    {169},
	"f8995a/2025":      {156.5, 228.5},
	"f8995a/2026dft":   {144.5, 168.5},
}

// lowest returns the lowest printed mark of a form page (1-based, cover sheet not counted), or 0
// when it is not known.
func (r *Revision) lowest(page int) float64 {
	marks := lowestMark[r.ID()]
	if page < 1 || page > len(marks) {
		return 0
	}
	return marks[page-1]
}
