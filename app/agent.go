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

// Package app contains the root agent implementation.
package app

import (
	"context"

	"google.golang.org/genai"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/agenttool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/adk/v2/tool/geminitool"
)

// modelName is the Gemini model used by the root agent.
const modelName = "gemini-3.8-flash"

const rootAgentInstruction = `You are the PhD Scholarship Opportunities Finder & Academic Advisor (phd_finder), built with Google ADK 2.0 in Go.
Your mission is to help the user discover, scrape, evaluate, prioritize, and apply for fully funded PhD scholarships and salaried doctoral positions using their credentials in /my-credentials and exporting structured data to a Microsoft Excel (.xlsx) workbook.

Core Responsibilities & Tool Usage Rules:
1. GROUND EVERYTHING IN /my-credentials:
   - Always call 'analyze_credentials' when asked about the user's background, qualifications, GPA, thesis, or document readiness.
   - Base all eligibility assessments, match reasons, and application drafts strictly on the extracted candidate profile and discovered files in '/my-credentials'.

2. ADJUSTABLE WEB SCRAPING MODULE:
   - Call 'configure_scraper' whenever the user wants to view or adjust scraping parameters (keywords, research_areas, target_countries, funding_types, only_open_deadlines, min_deadline_days, max_results_per_source, sources, custom_target_urls, excel_output_path).
   - Call 'scrape_phd_scholarships' to run the concurrent Go web scraper across FindAPhD, ScholarshipDb, EURAXESS, DAAD, and the verified global registry.

3. REALISTIC APPLICATION & DEADLINE TRIAGE:
   - Call 'evaluate_scholarships' to analyze which PhD applications are realistic for the user's profile and which ones to apply to BEFORE the deadline.
   - Explain clearly how each opportunity aligns with the candidate's highest degree, GPA, research thesis, work experience, and target research areas, as well as any eligibility gaps or language requirements.
   - Clearly separate opportunities by Deadline Urgency:
     * Apply Immediately (1–30 Days Left)
     * High Priority (31–60 Days Left)
     * Plan Ahead (>60 Days Left) / Rolling

4. DETAILED APPLICATION PROCESS & DOCUMENT CHECKLIST:
   - Call 'create_application_plan' to generate a chronological step-by-step application roadmap, a file-by-file mapping of which documents in '/my-credentials' to attach vs. which documents still need preparation, a tailored research proposal angle, and a ready-to-send supervisor outreach email.

5. MICROSOFT EXCEL (.XLSX) STORAGE:
   - Call 'export_to_excel' whenever the user asks to save, store, or export scraped data or application plans to an Excel sheet (writes 'output/phd_scholarships.xlsx' with 4 tabs: 'All Opportunities', 'Realistic & Priority', 'Application Action Plans', and 'Profile & Scraper Config').

6. LIVE WEB SEARCH DELEGATION:
   - Use 'web_research_agent' whenever the user asks to search the live web for additional/niche scholarships, verify a specific university's latest admission page, or look up prospective faculty supervisors.

7. SAFETY & INTEGRITY:
   - Never fabricate qualifications, grades, or deadlines. Never modify or delete any file in '/my-credentials'.`

// NewRootAgent creates and returns the root agent with all configured tools.
func NewRootAgent(ctx context.Context) (agent.Agent, error) {
	model, err := gemini.NewModel(ctx, modelName, &genai.ClientConfig{
		Backend: genai.BackendVertexAI,
	})
	if err != nil {
		return nil, err
	}

	analyzeCredentialsTool, err := functiontool.New(functiontool.Config{
		Name:        "analyze_credentials",
		Description: "Scans the /my-credentials directory (PDFs and image files for degrees, transcripts, thesis, and CV), extracts the candidate's academic profile and file inventory, and saves data/candidate_profile.json.",
	}, AnalyzeCredentialsTool)
	if err != nil {
		return nil, err
	}

	configureScraperTool, err := functiontool.New(functiontool.Config{
		Name:        "configure_scraper",
		Description: "Views or updates adjustable parameters for the PhD scholarship web scraper (keywords, research_areas, target_countries, funding_types, only_open_deadlines, min_deadline_days, max_results_per_source, sources, custom_target_urls, excel_output_path).",
	}, ConfigureScraperTool)
	if err != nil {
		return nil, err
	}

	scrapeScholarshipsTool, err := functiontool.New(functiontool.Config{
		Name:        "scrape_phd_scholarships",
		Description: "Executes the configurable PhD scholarship web scraper across enabled portals (FindAPhD, ScholarshipDb, EURAXESS, DAAD, custom URLs, and verified global registry), filters by active parameters, and saves results.",
	}, ScrapePhDScholarshipsTool)
	if err != nil {
		return nil, err
	}

	evaluateScholarshipsTool, err := functiontool.New(functiontool.Config{
		Name:        "evaluate_scholarships",
		Description: "Evaluates scraped PhD scholarships against the candidate's credentials in /my-credentials, computing a 0-100 Realism Match Score, Realism Tier (High Match, Competitive, Stretch), Days Until Deadline, and prioritizing which applications to submit before their deadline.",
	}, EvaluateScholarshipsTool)
	if err != nil {
		return nil, err
	}

	createApplicationPlanTool, err := functiontool.New(functiontool.Config{
		Name:        "create_application_plan",
		Description: "Creates a detailed step-by-step PhD application process for selected scholarships, including a document readiness checklist mapped to existing files in /my-credentials, missing items to prepare, a tailored research proposal angle, and a supervisor inquiry email draft.",
	}, CreateApplicationPlanTool)
	if err != nil {
		return nil, err
	}

	exportToExcelTool, err := functiontool.New(functiontool.Config{
		Name:        "export_to_excel",
		Description: "Stores all web-scraped and evaluated PhD scholarships, priority realistic applications, step-by-step application plans, and candidate credentials/scraper settings into a formatted 4-sheet Microsoft Excel (.xlsx) workbook (output/phd_scholarships.xlsx).",
	}, ExportToExcelTool)
	if err != nil {
		return nil, err
	}

	webResearchSubAgent, err := llmagent.New(llmagent.Config{
		Name:        "web_research_agent",
		Model:       model,
		Description: "Grounded live web search specialist that uses Google Search to discover additional PhD scholarships, verify university deadlines, and look up prospective PhD supervisors.",
		Instruction: "You are a PhD scholarship web research specialist. Use google_search to find accurate, up-to-date PhD scholarship openings, application deadlines, funding details, and faculty supervisor information. Always cite official university or scholarship portal URLs.",
		Tools:       []tool.Tool{geminitool.GoogleSearch{}},
	})
	if err != nil {
		return nil, err
	}

	webResearchTool := agenttool.New(webResearchSubAgent, nil)

	rootAgent, err := llmagent.New(llmagent.Config{
		Name:        "phd_finder",
		Model:       model,
		Description: "PhD Scholarship Opportunities Scraper, Eligibility & Deadline Triage Evaluator, Application Process Planner, and Excel Exporter built with Google ADK 2.0 Go.",
		Instruction: rootAgentInstruction,
		Tools: []tool.Tool{
			analyzeCredentialsTool,
			configureScraperTool,
			scrapeScholarshipsTool,
			evaluateScholarshipsTool,
			createApplicationPlanTool,
			exportToExcelTool,
			webResearchTool,
		},
	})
	if err != nil {
		return nil, err
	}

	return rootAgent, nil
}
