package notification

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

type Reporter interface {
	Report([]model.Lead) error
}

type Email interface {
	Send(context.Context, []model.Lead) error
}

type WhatsApp interface {
	Send(context.Context, []model.Lead) error
}

type Console struct{}

func (Console) Report(leads []model.Lead) error {
	if len(leads) == 0 {
		fmt.Println("No new leads to report.")
		return nil
	}
	fmt.Printf("Top %d new BizDeploy lead(s):\n", len(leads))
	for i, lead := range leads {
		fmt.Printf("%d. %q — %q (%q), score %d\n", i+1, lead.Name, lead.URL, lead.Location, lead.Score)
		for _, tech := range lead.Technologies {
			fmt.Printf("   %q [%s]: %q\n", tech.Name, tech.Confidence, tech.Evidence)
			if tech.SourceURL != "" {
				fmt.Printf("      source: %q, observed: %s\n", tech.SourceURL, tech.ObservedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
			}
		}
	}
	return nil
}

type CSV struct {
	Path string
}

func (r CSV) Report(leads []model.Lead) error {
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o750); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	file, err := os.OpenFile(r.Path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create CSV report: %w", err)
	}
	writer := csv.NewWriter(file)
	if err := writer.Write([]string{"rank", "score", "business_name", "website_url", "location",
		"category", "technologies", "technology_evidence", "contact_page", "phone", "discovered_at"}); err != nil {
		file.Close()
		return err
	}
	for i, lead := range leads {
		var techNames, evidence []string
		for _, tech := range lead.Technologies {
			techNames = append(techNames, tech.Name+" ("+tech.Confidence+")")
			evidence = append(evidence, tech.Name+": "+tech.Evidence)
		}
		record := []string{
			strconv.Itoa(i + 1), strconv.Itoa(lead.Score), spreadsheetSafe(lead.Name), spreadsheetSafe(lead.URL),
			spreadsheetSafe(lead.Location), spreadsheetSafe(lead.Category), spreadsheetSafe(strings.Join(techNames, "; ")),
			spreadsheetSafe(strings.Join(evidence, "; ")), spreadsheetSafe(lead.ContactPage),
			spreadsheetSafe(lead.Phone), lead.DiscoveredAt.Format("2006-01-02T15:04:05Z07:00"),
		}
		if err := writer.Write(record); err != nil {
			file.Close()
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func spreadsheetSafe(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@\t\r\n", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
