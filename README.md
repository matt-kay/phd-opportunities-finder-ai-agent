# PhD Scholarship Opportunities Finder & Advisor (`phd-finder`)

An AI agent for **PhD scholarship web scraping, credential matching, deadline triage, step-by-step application planning, and Microsoft Excel reporting**, built in Go with **Google ADK 2.0 (`google.golang.org/adk/v2`)**.

---

## Core Features

1. **Multimodal Credential Ingestion (`analyze_credentials`)**
   - Scans your [`my-credentials/`](./my-credentials) directory (PDFs and image scans of transcripts, degree certificates, thesis/writing samples, and CV) in read-only mode.
   - Loads your baseline academic profile from [`config/candidate_profile.example.json`](./config/candidate_profile.example.json) (or generates `data/candidate_profile.json`) and supports live Gemini multimodal file inspection (`inspect_specific_file`).

2. **Configurable Web Scraping Module (`configure_scraper` & `scrape_phd_scholarships`)**
   - Adjustable scraping parameters persisted in [`config/scraper_config.json`](./config/scraper_config.json):
     - `keywords`, `research_areas`, `target_countries`, `funding_types`, `only_open_deadlines`, `min_deadline_days`, `max_results_per_source`, `sources` (`findaphd`, `scholarshipdb`, `euraxess`, `daad`, `curated_global`), and `custom_target_urls`.
   - Includes a grounded live web research sub-agent (`web_research_agent`) powered by `geminitool.GoogleSearch{}`.

3. **Realism & Deadline Triage Engine (`evaluate_scholarships`)**
   - Computes a **0–100 Realism Match Score** and tier (`High Match (Realistic)`, `Competitive Match`, `Stretch / Conditional`).
   - Categorizes deadlines into `Apply Immediately (1–30 Days)`, `High Priority (31–60 Days)`, `Plan Ahead (61–120 Days)`, `Rolling / Open`, and `Expired`.

4. **Detailed Step-by-Step Application Process (`create_application_plan`)**
   - Generates a 5-phase chronological application timeline prior to the deadline.
   - Maps required application documents directly to your files in [`my-credentials/`](./my-credentials) versus documents still needed.
   - Drafts a tailored Research Proposal angle and a **Supervisor Inquiry Email**.

5. **Multi-Sheet Microsoft Excel Workbook (`export_to_excel`)**
   - Generates timestamped `.xlsx` workbooks in [`output/`](./output) with 4 formatted worksheets:
     1. **`All Opportunities`**
     2. **`Realistic & Priority`**
     3. **`Application Action Plans`**
     4. **`Profile & Scraper Config`**

---

## Quick Start

### 1. Configure Environment
```bash
cp .env.example .env
```
Edit `.env` with your Google Cloud Vertex AI project or Gemini API key.

### 2. Add Your Credentials
1. Place your transcripts, certificates, thesis PDF, and CV in [`my-credentials/`](./my-credentials).
2. Customize [`config/candidate_profile.example.json`](./config/candidate_profile.example.json) and [`config/scraper_config.json`](./config/scraper_config.json).

### 3. Run the Agent or Batch Pipeline
```bash
# Run interactive console agent
go run . console

# Or launch the ADK web UI on port 8501
go run . web -port 8501 api webui

# Or run the standalone batch scrape-to-Excel CLI pipeline
go run ./cmd/pipeline
```

### 4. Run Tests
```bash
go test -v ./...
```

---

## Project Structure

```text
├── app/
│   ├── agent.go          # Root ADK 2.0 Go agent & tool definitions
│   ├── credentials.go    # /my-credentials scanner & Gemini multimodal inspector
│   ├── scraper.go        # Concurrent Go PhD portal scrapers & configurable filters
│   ├── evaluator.go      # Realism scoring, deadline triage & application plan builder
│   ├── excel.go          # 4-sheet Microsoft Excel (.xlsx) exporter (excelize/v2)
│   ├── types.go          # Domain types for profiles, scholarships & plans
│   └── agent_test.go     # Unit tests
├── cmd/
│   └── pipeline/main.go  # Standalone CLI batch runner
├── config/
│   ├── candidate_profile.example.json
│   └── scraper_config.json
├── my-credentials/       # Drop your PDFs/JPEGs here (git-ignored)
├── output/               # Generated Excel (.xlsx) workbooks (git-ignored)
└── main.go               # Minimal ADK agent entrypoint
```
