package notification

import (
	"encoding/csv"
	"os"
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func TestCSVReporterEscapesSpreadsheetFormulas(t *testing.T) {
	path := t.TempDir() + "/leads.csv"
	reporter := CSV{Path: path}
	if err := reporter.Report([]model.Lead{{Name: "=HYPERLINK(\"https://example.invalid\")"}}); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := records[1][2]; got != "'=HYPERLINK(\"https://example.invalid\")" {
		t.Fatalf("CSV business name = %q, want formula-safe prefix", got)
	}
}
