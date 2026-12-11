# ✨ Messy Address LLM Parser — Setup & Customization Guide

> **Creative Bonus (Spec 3.3)**: *"An LLM that turns a messy address into the structured input."*  
> This feature lives **strictly inside the Presentation Web UI (`cmd/web`)** as an upstream edge adapter. The core CLI engine (`cmd/engine` / `./run.sh`) remains **100% offline, deterministic, zero-LLM, and zero-clock**.

---

## 1. How It Works

```text
Messy Vietnamese Free-Text
  "230 Dai lo Binh Duong, P. Phu Cuong, TDM, BD (goi truoc)"
        │
        ▼
  POST /api/parse-address  (cmd/web/addr_llm.go)
  • Catalog-grounded prompt built dynamically from loaded DataStore
  • Calls Gemini (Vertex AI ADC or Google AI Studio) with strict JSON schema
  • Strips street/notes, restores diacritics, expands slang, flags ambiguities
        │
        ▼  Structured RawAddress JSON
  Existing Deterministic Go Engine (100% Offline Core)
  • Validates, maps Merger Day, routes Dijkstra, prices in pure integers
```

- **Zero extra Go dependencies**: Uses Go's standard library `net/http` directly against the Gemini `generateContent` REST API (and `oauth2.googleapis.com/token` for ADC).
- **Safe Disabled State**: If no credentials are configured on a machine, `POST /api/parse-address` returns `503 Service Unavailable` and the **`New Order`** drawer displays an **`AI Offline`** badge with the AI validation toggle disabled — structured orders and all tests still work 100% offline.

---

## 2. Quick Setup for Newcomers

Choose **any one** of the three authentication options below. If multiple are set, priority order is: `GEMINI_API_KEY` → `VERTEX_API_KEY` → `VERTEX_ACCESS_TOKEN` → **Vertex AI ADC**.

### Option A: Vertex AI with Application Default Credentials (ADC) — Recommended
No static API keys required; tokens auto-refresh in memory every hour.

#### Step 1: Ensure `gcloud` uses Python 3.10+ (macOS tip)
If `gcloud` fails with *"You are running gcloud with Python 3.9, which is no longer supported"*:
```bash
brew install python@3.12
```
Add these two lines to your `~/.zshrc` (adjust the `google-cloud-sdk` path if installed via Homebrew):
```bash
export CLOUDSDK_PYTHON="/opt/homebrew/opt/python@3.12/bin/python3.12"
export PATH="$HOME/google-cloud-sdk/bin:$PATH"
```
Reload your shell and verify:
```bash
source ~/.zshrc
gcloud --version
```

#### Step 2: Log in with ADC & set your GCP project
```bash
gcloud auth application-default login
gcloud auth application-default set-quota-project YOUR_GCP_PROJECT_ID
gcloud services enable aiplatform.googleapis.com --project=YOUR_GCP_PROJECT_ID
```
This writes `~/.config/gcloud/application_default_credentials.json` with `type: "authorized_user"` and `quota_project_id`.

#### Step 3: Start the Web UI (zero env vars needed!)
```bash
make web
```
Confirm the startup banner prints:
```text
  LLM parser:    Vertex AI (ADC) · gemini-3-flash-preview
```
Open `http://localhost:8080` → click **`+ New Order`** → the header pill shows **`Vertex AI (ADC)`** with a green dot and **`Validate addresses with AI before quoting`** is enabled for both **Structured Fields** and **Free-Text / Paste** modes (with **Apply AI & Quote** vs **Skip AI & Quote As-Is** review).

---

### Option B: Google AI Studio (Fastest API Key Setup)
1. Create a key at https://aistudio.google.com/apikey.
2. Start the Web UI with the key in your shell (never commit keys to git; `.env` is gitignored):
   ```bash
   GEMINI_API_KEY="AIza..." make web
   ```
   *(If Google AI Studio uses a different model ID than Vertex AI, pass `GEMINI_MODEL` — see Section 4.)*

---

### Option C: Vertex AI Express Key or Short-Lived Bearer Token
```bash
# Vertex AI Express API key
VERTEX_API_KEY="your-vertex-key" make web

# Or manual GCP Bearer token
VERTEX_PROJECT="your-project-id" \
VERTEX_LOCATION="global" \
VERTEX_ACCESS_TOKEN="$(gcloud auth print-access-token)" \
make web
```

---

## 3. Environment Variables Reference

| Variable | Required? | Default | Purpose |
|---|---|---|---|
| `GEMINI_MODEL` | No | `gemini-3-flash-preview` | Gemini model ID to invoke |
| `VERTEX_LOCATION` (or `GOOGLE_CLOUD_LOCATION`) | No | `global` | Vertex AI endpoint region (`global`, `us-central1`, `asia-southeast1`, etc.) |
| `VERTEX_PROJECT` (or `GOOGLE_CLOUD_PROJECT`) | No* | ADC `quota_project_id` | GCP project ID for Vertex AI (*required only if ADC file lacks `quota_project_id`) |
| `GOOGLE_APPLICATION_CREDENTIALS` | No | `~/.config/gcloud/application_default_credentials.json` | Custom path to an `authorized_user` ADC JSON file |
| `GEMINI_API_KEY` (or `GOOGLE_API_KEY`) | No | — | Uses Google AI Studio (`generativelanguage.googleapis.com`) |
| `VERTEX_API_KEY` | No | — | Uses Vertex AI Express Mode |
| `VERTEX_ACCESS_TOKEN` | No | — | Uses a pre-fetched OAuth2 Bearer token for Vertex AI |

---

## 4. How to Change the Model or Region

### Temporarily (Per Run — No Code Changes)
Override at launch via environment variables:
```bash
GEMINI_MODEL="gemini-2.5-flash" VERTEX_LOCATION="us-central1" make web
```
Or with Google AI Studio:
```bash
GEMINI_API_KEY="AIza..." GEMINI_MODEL="gemini-2.5-flash" make web
```

### Permanently (Code Defaults)
Edit the two constants at the top of [`cmd/web/addr_llm.go`](../cmd/web/addr_llm.go#L23-L27):
```go
const (
	defaultGeminiModel    = "gemini-3-flash-preview"
	defaultVertexLocation = "global"
	defaultOAuthTokenURL  = "https://oauth2.googleapis.com/token"
)
```
Then run `make test-web` (update `wantPath` in [`cmd/web/addr_llm_test.go`](../cmd/web/addr_llm_test.go) if you change the default region/model asserted in the ADC test).

---

## 5. How to Update the Prompt, Schema, or Examples

### 1. System Prompt & Catalog Grounding
Edit `buildSystemPrompt()` in [`cmd/web/addr_llm.go`](../cmd/web/addr_llm.go#L370-L407):
- The prompt automatically injects `ds.MergerDate`, `ds.Provinces`, and `ds.MappingRows` at request time — **never hardcode province or ward lists** in the prompt.
- To tune behavior (e.g., handle new Vietnamese abbreviations, prefer 2-tier post-merger format, add stricter ambiguity rules, or change output language for `changes`/`warnings`), edit the numbered `Rules:` lines inside `buildSystemPrompt()`.

### 2. Structured JSON Output Schema & Generation Config
Edit `Parse()` in [`cmd/web/addr_llm.go`](../cmd/web/addr_llm.go#L465-L492):
- `temperature`: currently `0` for maximum determinism.
- `responseMimeType`: `"application/json"` with explicit `responseSchema` enforcing `from`, `to`, `changes`, `warnings`, and `confidence`.
- If you add a new field to `responseSchema`, mirror it in `llmParsedPayload` and `ParseAddressResponse` in the same file, then render it in `runMessyAddressParse()` in [`cmd/web/static/app.js`](../cmd/web/static/app.js).

### 3. Quick Messy Example Buttons in the UI
Edit the `MESSY_EXAMPLES` array near the top of [`cmd/web/static/app.js`](../cmd/web/static/app.js) and the corresponding button labels in `#addrFreetextPanel` inside `#orderDrawerBackdrop` in [`cmd/web/static/index.html`](../cmd/web/static/index.html).

### 4. Verify After Any Change
All automated tests run **100% offline** using mocked `httptest.Server` endpoints (they isolate `HOME` and `GOOGLE_APPLICATION_CREDENTIALS` so local ADC never interferes):
```bash
make verify
```

---

## 6. Troubleshooting

| Symptom | Cause & Fix |
|---|---|
| **`Messy Address (LLM)` button is greyed out** | No ADC file with `quota_project_id` and no API key detected. Check startup banner (`LLM parser: ...`) and re-run `gcloud auth application-default login` + `set-quota-project`, or export `GEMINI_API_KEY`. |
| **`gemini API HTTP 404: Publisher model ... was not found`** | Model ID is not available or retired in that Vertex AI region. Try `VERTEX_LOCATION=global` and verify the model ID with `GEMINI_MODEL=...`. |
| **`gemini API HTTP 403` / permission denied** | Enable Vertex AI API (`gcloud services enable aiplatform.googleapis.com --project=YOUR_PROJECT`) and ensure your GCP account has the **Vertex AI User** (`roles/aiplatform.user`) role and billing enabled on the project. |
| **`gcloud failed to load ... Python 3.9`** | Install Homebrew Python 3.12 (`brew install python@3.12`) and export `CLOUDSDK_PYTHON="/opt/homebrew/opt/python@3.12/bin/python3.12"`. |
