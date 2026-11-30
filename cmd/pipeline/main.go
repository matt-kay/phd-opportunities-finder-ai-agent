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

// Package main provides a standalone CLI entrypoint (`go run ./cmd/pipeline`)
// to run the full PhD credential extraction, configurable scraping, eligibility
// & deadline triage, application process generation, and Excel (.xlsx) export.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"phd-finder/app"
)

func main() {
	keywordsFlag := flag.String("keywords", "", "Comma-separated keywords override (e.g. 'MLOps,Edge AI,Smart Agriculture')")
	countriesFlag := flag.String("countries", "", "Comma-separated target countries override (e.g. 'Netherlands,Germany,Sweden,Finland,UK,Canada')")
	minDaysFlag := flag.Int("min-days", -1, "Minimum days remaining before deadline")
	excelOutFlag := flag.String("excel", "", "Output path for Microsoft Excel workbook (default: output/phd_scholarships.xlsx)")
	flag.Parse()

	ctx := context.Background()

	// 1. Analyze credentials in /my-credentials
	credRes, err := app.LoadOrExtractCredentials(ctx, app.AnalyzeCredentialsArgs{
		ForceRefresh: true,
	})
	if err != nil {
		log.Fatalf("Credential extraction failed: %v", err)
	}
	fmt.Printf("✅ Extracted candidate profile for %s (%d files in /my-credentials) -> %s\n",
		credRes.Profile.FullName, credRes.TotalFilesDiscovered, credRes.ProfilePath)

	// 2. Apply any CLI parameter updates to scraper configuration
	var cfgArgs app.ConfigureScraperArgs
	if strings.TrimSpace(*keywordsFlag) != "" {
		cfgArgs.Keywords = strings.Split(*keywordsFlag, ",")
	}
	if strings.TrimSpace(*countriesFlag) != "" {
		cfgArgs.TargetCountries = strings.Split(*countriesFlag, ",")
	}
	if *minDaysFlag >= 0 {
		v := *minDaysFlag
		cfgArgs.MinDeadlineDays = &v
	}
	if strings.TrimSpace(*excelOutFlag) != "" {
		cfgArgs.ExcelOutputPath = strings.TrimSpace(*excelOutFlag)
	}
	cfgRes, err := app.ConfigureScraperTool(nil, cfgArgs)
	if err != nil {
		log.Fatalf("Scraper configuration failed: %v", err)
	}
	fmt.Printf("✅ Active scraper configuration (%s): countries=%v, keywords=%v\n",
		cfgRes.ConfigPath, cfgRes.Config.TargetCountries, cfgRes.Config.Keywords)

	// 3. Scrape PhD scholarships across enabled sources
	scrapeRes, err := app.RunConfiguredScraper(ctx, app.ScrapePhDScholarshipsArgs{}, time.Now())
	if err != nil {
		log.Fatalf("Web scraping failed: %v", err)
	}
	fmt.Printf("✅ Scraped & evaluated %d PhD opportunities across portals -> %s\n",
		scrapeRes.TotalScraped, scrapeRes.RawDataPath)

	// 4. Evaluate realism & deadline triage
	evalRes, err := app.EvaluateScholarshipsTool(nil, app.EvaluateScholarshipsArgs{})
	if err != nil {
		log.Fatalf("Evaluation failed: %v", err)
	}
	fmt.Printf("✅ Realism & Deadline Triage: %d High Match, %d Competitive, %d Stretch (%d Apply Immediately)\n",
		evalRes.HighMatchCount, evalRes.CompetitiveCount, evalRes.StretchCount, evalRes.ApplyImmediatelyCount)

	// 5. Generate detailed application plans & Export to Microsoft Excel (.xlsx)
	planRes, err := app.CreateApplicationPlanTool(nil, app.CreateApplicationPlanArgs{
		AutoExportToExcel: false,
	})
	if err != nil {
		log.Fatalf("Application plan generation failed: %v", err)
	}
	fmt.Printf("✅ Generated %d detailed step-by-step application plans -> %s\n",
		planRes.TotalPlans, planRes.PlansSavedPath)

	expRes, err := app.ExportToExcelTool(nil, app.ExportToExcelArgs{
		OutputPath:              cfgRes.Config.ExcelOutputPath,
		IncludeApplicationPlans: true,
	})
	if err != nil {
		log.Fatalf("Excel export failed: %v", err)
	}
	fmt.Printf("📊 Microsoft Excel workbook saved to: %s (Sheets: %s)\n",
		expRes.ExcelFilePath, strings.Join(expRes.SheetsCreated, " | "))
}
