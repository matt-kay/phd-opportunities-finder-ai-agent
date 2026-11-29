// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"google.golang.org/adk/v2/agent"
)

// ExportToExcelArgs defines input parameters for the export_to_excel tool.
type ExportToExcelArgs struct {
	OutputPath              string `json:"output_path,omitempty" jsonschema:"Optional file path for the Excel workbook (defaults to output/phd_scholarships.xlsx)"`
	IncludeApplicationPlans bool   `json:"include_application_plans,omitempty" jsonschema:"If true, ensures detailed application action plans are generated and included in the 'Application Action Plans' sheet"`
}

// ExportToExcelResult is returned by the export_to_excel tool.
type ExportToExcelResult struct {
	ExcelFilePath          string   `json:"excel_file_path"`
	SheetsCreated          []string `json:"sheets_created"`
	TotalOpportunities     int      `json:"total_opportunities"`
	RealisticPriorityCount int      `json:"realistic_priority_count"`
	ApplicationPlansCount  int      `json:"application_plans_count"`
	SummaryMessage         string   `json:"summary_message"`
}

// ExportToExcelTool writes the scraped and evaluated PhD scholarships, priority realistic matches,
// detailed application processes, and candidate profile/scraper settings to a multi-sheet Microsoft Excel (.xlsx) file.
func ExportToExcelTool(ctx agent.Context, args ExportToExcelArgs) (ExportToExcelResult, error) {
	var stdCtx context.Context = context.Background()
	if ctx != nil {
		stdCtx = ctx
	}

	cfg := LoadScraperConfig(defaultScraperConfigPath)
	outPath := strings.TrimSpace(args.OutputPath)
	if outPath == "" {
		outPath = cfg.ExcelOutputPath
	}
	if outPath == "" {
		outPath = defaultExcelOutputPath
	}

	credRes, err := LoadOrExtractCredentials(stdCtx, AnalyzeCredentialsArgs{})
	if err != nil {
		return ExportToExcelResult{}, fmt.Errorf("loading credentials for Excel export: %w", err)
	}

	evaluated, err := loadScholarshipsJSON(defaultEvaluatedScholarshipsPath)
	if err != nil || len(evaluated) == 0 {
		evalRes, eErr := EvaluateScholarshipsTool(ctx, EvaluateScholarshipsArgs{})
		if eErr != nil {
			return ExportToExcelResult{}, fmt.Errorf("evaluating scholarships for Excel export: %w", eErr)
		}
		evaluated = evalRes.Opportunities
	}

	plans, err := loadApplicationPlansJSON(defaultApplicationPlansPath)
	if err != nil || len(plans) == 0 || args.IncludeApplicationPlans {
		planRes, pErr := CreateApplicationPlanTool(ctx, CreateApplicationPlanArgs{})
		if pErr == nil {
			plans = planRes.Plans
		}
	}

	return ExportToExcelInternal(evaluated, credRes.Profile, cfg, plans, outPath)
}

// uniqueOutputFilePath ensures we never overwrite an existing output file by appending a
// timestamp (and numeric counter if needed) to the base filename.
func uniqueOutputFilePath(requestedPath string) string {
	if strings.TrimSpace(requestedPath) == "" {
		requestedPath = defaultExcelOutputPath
	}
	if !strings.HasSuffix(strings.ToLower(requestedPath), ".xlsx") {
		requestedPath += ".xlsx"
	}

	dir := filepath.Dir(requestedPath)
	ext := filepath.Ext(requestedPath)
	base := strings.TrimSuffix(filepath.Base(requestedPath), ext)

	nowStr := time.Now().Format("20060102_150405")
	candidate := filepath.Join(dir, fmt.Sprintf("%s_%s%s", base, nowStr, ext))

	for counter := 1; ; counter++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(dir, fmt.Sprintf("%s_%s_%d%s", base, nowStr, counter, ext))
	}
}

// ExportToExcelInternal creates the formatted 4-sheet Microsoft Excel (.xlsx) workbook with a unique non-overwriting filename.
func ExportToExcelInternal(
	opportunities []ScholarshipOpportunity,
	profile CandidateProfile,
	cfg ScraperConfig,
	plans []ApplicationPlan,
	outPath string,
) (ExportToExcelResult, error) {
	outPath = uniqueOutputFilePath(outPath)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return ExportToExcelResult{}, fmt.Errorf("creating output directory: %w", err)
	}

	if len(plans) == 0 && len(opportunities) > 0 {
		now := time.Now()
		topSelected := selectScholarshipsForPlanning(opportunities, nil, 4)
		for _, opp := range topSelected {
			plans = append(plans, buildDetailedPlanForOpportunity(opp, profile, now))
		}
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	sheetAll := "All Opportunities"
	sheetPriority := "Realistic & Priority"
	sheetPlans := "Application Action Plans"
	sheetProfile := "Profile & Scraper Config"

	_ = f.SetSheetName("Sheet1", sheetAll)
	_, _ = f.NewSheet(sheetPriority)
	_, _ = f.NewSheet(sheetPlans)
	_, _ = f.NewSheet(sheetProfile)

	// Define styles
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 11, Family: "Calibri"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1B365D"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "D9D9D9", Style: 1},
			{Type: "right", Color: "D9D9D9", Style: 1},
			{Type: "top", Color: "D9D9D9", Style: 1},
			{Type: "bottom", Color: "D9D9D9", Style: 1},
		},
	})

	highMatchStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "0B4F26", Bold: true, Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"E2F4E8"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
	})

	competitiveStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "664D03", Bold: true, Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"FFF3CD"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
	})

	stretchStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Color: "842029", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"F8D7DA"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
	})

	bodyStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Family: "Calibri"},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "E5E7EB", Style: 1},
			{Type: "right", Color: "E5E7EB", Style: 1},
			{Type: "top", Color: "E5E7EB", Style: 1},
			{Type: "bottom", Color: "E5E7EB", Style: 1},
		},
	})

	// 1. Populate "All Opportunities"
	writeOpportunitiesSheet(f, sheetAll, opportunities, headerStyle, bodyStyle, highMatchStyle, competitiveStyle, stretchStyle)

	// 2. Populate "Realistic & Priority" (filtered to realistic, non-expired, sorted by urgency + realism score)
	var realisticPriority []ScholarshipOpportunity
	for _, opp := range opportunities {
		if opp.IsRealistic && opp.UrgencyBucket != "Expired" {
			realisticPriority = append(realisticPriority, opp)
		}
	}
	sort.Slice(realisticPriority, func(i, j int) bool {
		iRank := urgencySortRank(realisticPriority[i].UrgencyBucket)
		jRank := urgencySortRank(realisticPriority[j].UrgencyBucket)
		if iRank != jRank {
			return iRank < jRank
		}
		if realisticPriority[i].RealismScore != realisticPriority[j].RealismScore {
			return realisticPriority[i].RealismScore > realisticPriority[j].RealismScore
		}
		return realisticPriority[i].DaysUntilDeadline < realisticPriority[j].DaysUntilDeadline
	})
	writeOpportunitiesSheet(f, sheetPriority, realisticPriority, headerStyle, bodyStyle, highMatchStyle, competitiveStyle, stretchStyle)

	// 3. Populate "Application Action Plans"
	writeApplicationPlansSheet(f, sheetPlans, plans, headerStyle, bodyStyle)

	// 4. Populate "Profile & Scraper Config"
	writeProfileAndConfigSheet(f, sheetProfile, profile, cfg, headerStyle, bodyStyle)

	if idx, err := f.GetSheetIndex(sheetPriority); err == nil && idx >= 0 {
		f.SetActiveSheet(idx)
	}

	if err := f.SaveAs(outPath); err != nil {
		return ExportToExcelResult{}, fmt.Errorf("saving Excel file %q: %w", outPath, err)
	}

	sheets := []string{sheetAll, sheetPriority, sheetPlans, sheetProfile}
	msg := fmt.Sprintf("Successfully generated Microsoft Excel workbook at %s with %d total PhD opportunities, %d priority realistic matches, and %d step-by-step application action plans across 4 worksheets.",
		outPath, len(opportunities), len(realisticPriority), len(plans))

	return ExportToExcelResult{
		ExcelFilePath:          outPath,
		SheetsCreated:          sheets,
		TotalOpportunities:     len(opportunities),
		RealisticPriorityCount: len(realisticPriority),
		ApplicationPlansCount:  len(plans),
		SummaryMessage:         msg,
	}, nil
}

func urgencySortRank(bucket string) int {
	switch {
	case strings.HasPrefix(bucket, "Apply Immediately"):
		return 1
	case strings.HasPrefix(bucket, "High Priority"):
		return 2
	case strings.HasPrefix(bucket, "Plan Ahead"):
		return 3
	case strings.HasPrefix(bucket, "Rolling"):
		return 4
	case strings.HasPrefix(bucket, "Long Horizon"):
		return 5
	default:
		return 6
	}
}

func writeOpportunitiesSheet(
	f *excelize.File,
	sheet string,
	items []ScholarshipOpportunity,
	headerStyle, bodyStyle, highMatchStyle, competitiveStyle, stretchStyle int,
) {
	headers := []string{
		"ID",
		"Scholarship / Doctoral Position Title",
		"University / Institution",
		"Department / Group",
		"Country",
		"Source Portal",
		"Funding Type",
		"Stipend / Financial Value",
		"Application Deadline",
		"Days Until Deadline",
		"Deadline Urgency Triage",
		"Apply Before Deadline?",
		"Realism Score (0-100)",
		"Realism Match Tier",
		"Is Realistic For Profile?",
		"Why Realistic (Matched to /my-credentials)",
		"Eligibility Gaps / Watchouts",
		"Ready Documents in /my-credentials",
		"Missing Documents to Prepare",
		"Recommended Next Action",
		"Official Application URL",
	}

	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, headerStyle)
	}
	_ = f.SetRowHeight(sheet, 1, 32)

	for rowIdx, opp := range items {
		r := rowIdx + 2
		daysLabel := fmt.Sprintf("%d", opp.DaysUntilDeadline)
		if opp.DaysUntilDeadline == 999 {
			daysLabel = "Rolling"
		}
		applyBeforeLabel := "NO (Expired / Low Priority)"
		if opp.ApplyBeforeDeadline && opp.IsRealistic {
			applyBeforeLabel = "YES - PRIORITY"
		} else if opp.ApplyBeforeDeadline {
			applyBeforeLabel = "Optional (Stretch)"
		}
		realisticLabel := "NO (Stretch)"
		if opp.IsRealistic {
			realisticLabel = "YES"
		}

		values := []any{
			opp.ID,
			opp.Title,
			opp.University,
			opp.Department,
			opp.Country,
			opp.Source,
			opp.FundingType,
			opp.StipendAmount,
			opp.Deadline,
			daysLabel,
			opp.UrgencyBucket,
			applyBeforeLabel,
			opp.RealismScore,
			opp.RealismTier,
			realisticLabel,
			strings.Join(opp.MatchReasons, "\n• "),
			strings.Join(opp.EligibilityGaps, "\n• "),
			strings.Join(opp.ReadyDocuments, "\n"),
			strings.Join(opp.MissingDocuments, "\n"),
			opp.RecommendedAction,
			opp.URL,
		}

		for colIdx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
			_ = f.SetCellStyle(sheet, cell, cell, bodyStyle)
		}

		// Highlight the Realism Score and Tier cells
		tierStyle := stretchStyle
		if opp.RealismTier == "High Match (Realistic)" {
			tierStyle = highMatchStyle
		} else if opp.RealismTier == "Competitive Match" {
			tierStyle = competitiveStyle
		}
		scoreCell, _ := excelize.CoordinatesToCellName(13, r)
		tierCell, _ := excelize.CoordinatesToCellName(14, r)
		_ = f.SetCellStyle(sheet, scoreCell, tierCell, tierStyle)

		if strings.HasPrefix(opp.URL, "http") {
			urlCell, _ := excelize.CoordinatesToCellName(21, r)
			_ = f.SetCellHyperLink(sheet, urlCell, opp.URL, "External")
		}
		_ = f.SetRowHeight(sheet, r, 72)
	}

	colWidths := map[string]float64{
		"A": 18, "B": 42, "C": 32, "D": 28, "E": 16, "F": 16,
		"G": 22, "H": 34, "I": 16, "J": 16, "K": 26, "L": 20,
		"M": 16, "N": 24, "O": 16, "P": 48, "Q": 40, "R": 45,
		"S": 45, "T": 45, "U": 38,
	}
	for col, w := range colWidths {
		_ = f.SetColWidth(sheet, col, col, w)
	}
}

func writeApplicationPlansSheet(f *excelize.File, sheet string, plans []ApplicationPlan, headerStyle, bodyStyle int) {
	headers := []string{
		"Scholarship ID",
		"Scholarship Title",
		"University & Country",
		"Deadline & Urgency",
		"Realism Score & Verdict",
		"Step-by-Step Application Process (Chronological)",
		"Credentials Ready in /my-credentials (Exact Files to Attach)",
		"Documents Still Needed / Actions to Prepare",
		"Tailored Research Proposal Angle (Leveraging M.Sc. Thesis)",
		"Draft Supervisor Inquiry Email",
		"Portal URL",
	}

	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, headerStyle)
	}
	_ = f.SetRowHeight(sheet, 1, 32)

	for rowIdx, p := range plans {
		r := rowIdx + 2

		var stepsFormatted []string
		for _, s := range p.StepByStepProcess {
			stepsFormatted = append(stepsFormatted, fmt.Sprintf("Step %d [%s | Target %s] %s:\n%s",
				s.StepNumber, s.Phase, s.TargetDate, s.ActionTitle, s.Details))
		}

		var readyDocs, neededDocs []string
		for _, d := range p.DocumentChecklist {
			if strings.HasPrefix(d.Status, "READY") {
				readyDocs = append(readyDocs, fmt.Sprintf("%s -> %s (%s)", d.RequirementName, strings.Join(d.MatchedFiles, ", "), d.ActionNotes))
			} else {
				neededDocs = append(neededDocs, fmt.Sprintf("%s -> %s", d.RequirementName, d.ActionNotes))
			}
		}

		values := []any{
			p.ScholarshipID,
			p.ScholarshipTitle,
			fmt.Sprintf("%s (%s)", p.University, p.Country),
			fmt.Sprintf("%s (%d days left — %s)", p.Deadline, p.DaysRemaining, p.UrgencyBucket),
			p.FeasibilityVerdict,
			strings.Join(stepsFormatted, "\n\n"),
			strings.Join(readyDocs, "\n\n"),
			strings.Join(neededDocs, "\n\n"),
			p.ResearchProposalAngle,
			p.SupervisorEmailDraft,
			p.PortalURL,
		}

		for colIdx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
			_ = f.SetCellStyle(sheet, cell, cell, bodyStyle)
		}
		if strings.HasPrefix(p.PortalURL, "http") {
			urlCell, _ := excelize.CoordinatesToCellName(11, r)
			_ = f.SetCellHyperLink(sheet, urlCell, p.PortalURL, "External")
		}
		_ = f.SetRowHeight(sheet, r, 140)
	}

	colWidths := map[string]float64{
		"A": 18, "B": 38, "C": 28, "D": 26, "E": 34,
		"F": 58, "G": 50, "H": 46, "I": 48, "J": 60, "K": 36,
	}
	for col, w := range colWidths {
		_ = f.SetColWidth(sheet, col, col, w)
	}
}

func writeProfileAndConfigSheet(f *excelize.File, sheet string, profile CandidateProfile, cfg ScraperConfig, headerStyle, bodyStyle int) {
	headers := []string{"Section / Category", "Field / File Name", "Extracted Value / Details", "Application & Configuration Notes"}
	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, headerStyle)
	}
	_ = f.SetRowHeight(sheet, 1, 30)

	type rowData struct {
		section string
		field   string
		value   string
		notes   string
	}

	rows := []rowData{
		{"Candidate Identity", "Full Name", profile.FullName, "Matches official transcripts & certificates in /my-credentials"},
		{"Candidate Identity", "Nationality & Location", fmt.Sprintf("%s (%s)", profile.Nationality, profile.Location), "Eligible for International, Developing Country (DAAD EPOS), and European salaried PhDs"},
		{"Candidate Identity", "Contact & Portfolio", fmt.Sprintf("%s | %s | %s", profile.Email, profile.LinkedIn, profile.GitHub), "Include GitHub & API redesign links on Academic CV"},
		{"Candidate Identity", "Highest Qualification", profile.HighestDegree, "Primary academic anchor for PhD admission"},
	}

	for _, q := range profile.Qualifications {
		rows = append(rows, rowData{
			section: "Academic Qualification",
			field:   fmt.Sprintf("%s in %s (%s)", q.Degree, q.Field, q.AwardDate),
			value:   fmt.Sprintf("%s (%s) — CGPA: %s (%s)", q.Institution, q.Location, q.CGPA, q.Classification),
			notes:   fmt.Sprintf("Thesis: %s | Files: %s", q.ThesisTitle, strings.Join(q.EvidenceFiles, ", ")),
		})
	}

	for _, inv := range profile.CredentialInventory {
		rows = append(rows, rowData{
			section: "Credential File (/my-credentials)",
			field:   inv.RelativePath,
			value:   fmt.Sprintf("%s — %s", inv.DocumentTitle, inv.VerifiedSummary),
			notes:   inv.UsageInPhDApp,
		})
	}

	rows = append(rows,
		rowData{"Scraper Parameter", "Keywords", strings.Join(cfg.Keywords, ", "), "Adjustable via configure_scraper tool or config/scraper_config.json"},
		rowData{"Scraper Parameter", "Research Areas", strings.Join(cfg.ResearchAreas, ", "), "Target PhD research domains"},
		rowData{"Scraper Parameter", "Target Countries", strings.Join(cfg.TargetCountries, ", "), "Geographic filter for scholarship scraping"},
		rowData{"Scraper Parameter", "Funding Types", strings.Join(cfg.FundingTypes, ", "), "Financial support filter"},
		rowData{"Scraper Parameter", "Only Open Deadlines", fmt.Sprintf("%v (Min Days Left: %d)", cfg.OnlyOpenDeadlines, cfg.MinDeadlineDays), "Filters out expired deadlines when true"},
		rowData{"Scraper Parameter", "Enabled Sources", strings.Join(cfg.Sources, ", "), "Portal scrapers active during scrape_phd_scholarships"},
		rowData{"Scraper Parameter", "Excel Output Path", cfg.ExcelOutputPath, "Default path where this workbook is written"},
	)

	for i, rd := range rows {
		r := i + 2
		vals := []any{rd.section, rd.field, rd.value, rd.notes}
		for colIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
			_ = f.SetCellStyle(sheet, cell, cell, bodyStyle)
		}
		_ = f.SetRowHeight(sheet, r, 42)
	}

	_ = f.SetColWidth(sheet, "A", "A", 28)
	_ = f.SetColWidth(sheet, "B", "B", 45)
	_ = f.SetColWidth(sheet, "C", "C", 65)
	_ = f.SetColWidth(sheet, "D", "D", 55)
}
