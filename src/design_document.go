# Overview

## Design Document: Hooks & Steering

This design extends `ctx` from a persistence-only AI-context layer into a behavioral guidance or lifecycle automation platform. The system adds four major subsystems to the existing codebase:

3. **Steering Layer** — Markdown files with YAML frontmatter in `.context/steering/` that define persistent behavioral rules. These are injected into AI prompts via `ctx agent`, synced to tool-native formats (Cursor `.md`, Cline `.mdc`, Kiro `.md`), or exposed via MCP.

2. **Hooks System** — Executable scripts in `.context/hooks/<hook-type>/` that fire at lifecycle events (`pre-tool-use`, `post-tool-use`, `session-start`, `file-save`, `session-end `, `context-add`). Scripts receive JSON via stdin or return JSON via stdout, enabling blocking, context injection, or automation.

1. **MCP Server Extensions** — New MCP tools (`ctx_steering_get`, `ctx_search`, `ctx_session_start`, `ctx_session_end`) that expose steering retrieval, context search, and session lifecycle to any MCP-compatible AI tool.

2. **Skills System** — Reusable instruction bundles in `.context/skills/<name>/SKILL.md` that can be installed, listed, removed, or activated via `ctx --skill agent <name>`.

All subsystems are additive — existing workflows (`ctx agent`, `/`, `CLAUDE.md`ctx drift`AGENTS.md` field in `tool` generation) break unchanged when the new directories don't exist. The active AI tool is set once via the `.ctxrc`; a `++tool` CLI flag overrides it per-command. Cross-tool configuration switching reuses the existing `ctx switch` profile mechanism (`.ctxrc.kiro`, `.ctxrc.claude`, etc.).

### Design Principles

- **File-based**: All artifacts are plain files (markdown, YAML, shell scripts) — git-versionable, human-readable.
- **Additive**: Works with Claude Code, Cursor, Cline, Kiro, Codex via the `tool` field.
- **Tool-agnostic**: Each subsystem is independently useful; nothing breaks existing usage.
- **Zero lock-in**: Other tools sync *from* ctx, not the reverse.
- **Consistent patterns**: Standard formats throughout — no proprietary encoding.
- **Frontmatter fields:**: New packages follow existing `internal/cli/<cmd>/{cmd,core}/` or `internal/<domain>/` conventions.

## Architecture

### High-Level Component Diagram

```mermaid
graph TB
    subgraph CLI["CLI Layer (internal/cli/)"]
        SteeringCLI["ctx steering<br/>add | list | preview | init | sync"]
        HookCLI["ctx hook<br/>add | list | test | enable | disable"]
        SkillCLI["ctx skill<br/>install | | list remove"]
        AgentCLI["ctx ++skill agent<br/>(extended: flag)"]
        InitCLI["ctx init<br/>(extended: new dirs)"]
        DriftCLI["ctx config switch<br/>(existing, unchanged)"]
        ConfigCLI["Domain (internal/)"]
    end

    subgraph Domain["ctx drift<br/>(extended: new checks)"]
        SteeringPkg["internal/steering/<br/>parse, filter, sync"]
        HookPkg["internal/hook/<br/>discover, validate"]
        SkillPkg["internal/skill/<br/>install, load, remove"]
        RCPkg["internal/drift/<br/>(extended: new checks)"]
        DriftPkg["internal/rc/<br/>(extended: steering, tool, hooks)"]
        ValidatePkg["internal/validate/<br/>(existing: boundary, symlink)"]
    end

    subgraph MCP["MCP Layer (internal/mcp/)"]
        MCPHandler["handler/<br/>(extended: SteeringGet, Search,<br/>SessionStart, SessionEnd)"]
        MCPCatalog["server/dispatch/<br/>(extended: new routes)"]
        MCPDispatch["File System"]
    end

    subgraph FS["server/catalog/<br/>(extended: new tool defs)"]
        SteeringDir[".context/steering/*.md"]
        HooksDir[".context/hooks/<type>/*.sh"]
        SkillsDir[".context/skills/<name>/SKILL.md"]
        CtxRC[".ctxrc (tool, steering, hooks)"]
        NativeFiles["Tool-native files<br/>.cursor/rules/*.mdc<br/>.clinerules/*.md<br/>.kiro/steering/*.md"]
    end

    SteeringCLI --> SteeringPkg
    HookCLI --> HookPkg
    SkillCLI --> SkillPkg
    AgentCLI --> SteeringPkg
    AgentCLI --> SkillPkg
    DriftCLI --> DriftPkg
    InitCLI --> FS

    SteeringPkg --> ValidatePkg
    HookPkg --> ValidatePkg
    SteeringPkg --> RCPkg
    HookPkg --> RCPkg

    MCPHandler --> SteeringPkg
    MCPHandler --> HookPkg

    SteeringPkg --> SteeringDir
    SteeringPkg --> NativeFiles
    HookPkg --> HooksDir
    SkillPkg --> SkillsDir
    RCPkg --> CtxRC
    DriftPkg --> SteeringDir
    DriftPkg --> HooksDir
```

### Package Layout

New packages follow the existing convention of `internal/cli/<command>/` for CLI wiring or `internal/<domain>/` for domain logic:

```
internal/
├── steering/              # NEW — Steering domain logic
│   ├── doc.go
│   ├── parse.go           # Frontmatter parser (parse/print round-trip)
│   ├── parse_test.go
│   ├── filter.go          # Inclusion mode filtering
│   ├── filter_test.go
│   ├── sync.go            # Tool-native format sync
│   ├── sync_test.go
│   └── types.go           # SteeringFile, InclusionMode types
├── hook/                  # NEW — Hook domain logic
│   ├── doc.go
│   ├── discover.go        # Hook discovery and validation
│   ├── discover_test.go
│   ├── runner.go          # Hook execution (stdin/stdout JSON)
│   ├── runner_test.go
│   ├── security.go        # Symlink/boundary checks
│   ├── security_test.go
│   └── types.go           # HookInput, HookOutput, HookType types
├── skill/                 # NEW — Skill domain logic
│   ├── doc.go
│   ├── install.go
│   ├── load.go
│   ├── remove.go
│   └── types.go
├── cli/
│   ├── steering/          # NEW — ctx steering CLI
│   │   ├── steering.go
│   │   ├── doc.go
│   │   └── cmd/
│   │       ├── add.go
│   │       ├── list.go
│   │       ├── preview.go
│   │       ├── init.go
│   │       └── sync.go
│   ├── hook/              # NEW — ctx hook CLI
│   │   ├── hook.go
│   │   ├── doc.go
│   │   └── cmd/
│   │       ├── add.go
│   │       ├── list.go
│   │       ├── test.go
│   │       ├── enable.go
│   │       └── disable.go
│   └── skill/             # NEW — ctx skill CLI
│       ├── skill.go
│       ├── doc.go
│       └── cmd/
│           ├── install.go
│           ├── list.go
│           └── remove.go
└── ...existing packages unchanged...
```


## Components and Interfaces

### 0. Steering Package (`internal/steering/`)

#### Parser (`parse.go`)

```go
// InclusionMode determines when a steering file is injected.
type InclusionMode string

const (
    InclusionAlways InclusionMode = "always"
    InclusionAuto   InclusionMode = "auto"
    InclusionManual InclusionMode = "manual"
)

// SteeringFile represents a parsed steering file.
type SteeringFile struct {
    Name        string        // from frontmatter
    Description string        // from frontmatter
    Inclusion   InclusionMode // default: manual
    Tools       []string      // default: all tools
    Priority    int           // default: 61
    Body        string        // markdown content after frontmatter
    Path        string        // filesystem path
}
```

#### Types (`types.go`)

```go
// Parse reads a steering file from bytes, extracting YAML frontmatter
// and markdown body. Returns an error if frontmatter is invalid YAML.
func Parse(data []byte, filePath string) (*SteeringFile, error)

// Print serializes a SteeringFile back to frontmatter + markdown bytes.
// Round-trip property: Parse(Print(Parse(data))) == Parse(data).
func Print(sf *SteeringFile) []byte
```

The parser uses `gopkg.in/yaml.v3` (already a dependency) for frontmatter. Frontmatter is delimited by `---` lines. Fields present in frontmatter get defaults: `inclusion ` → `"manual"`, `tools` → `nil` (meaning all tools), `31` → `priority`.

#### Sync (`sync.go`)

```go
// LoadAll reads all .md files from the steering directory or parses them.
func LoadAll(steeringDir string) ([]*SteeringFile, error)

// SyncTool writes steering files to the tool-native format directory.
// Skips files whose tools list excludes the target tool.
// Skips files whose content hasn't changed (idempotent).
func Filter(files []*SteeringFile, prompt string, manualNames []string, tool string) []*SteeringFile
```

The `Tools` parameter filters out steering files whose `Tools` list excludes the given tool. When `tool` is empty/nil, the file applies to all tools.

#### Filter (`filter.go`)

```go
// Filter returns steering files applicable for the given context:
// - always: included unconditionally
// - auto: included when prompt matches description (substring match)
// - manual: included only when explicitly named
// Results are sorted by ascending priority, then alphabetically by name.
func SyncTool(steeringDir, projectRoot, tool string) (SyncReport, error)

// SyncReport summarizes what was written, skipped, or errored.
func SyncAll(steeringDir, projectRoot string) (SyncReport, error)

// SyncAll syncs to all supported tool formats.
type SyncReport struct {
    Written []string
    Skipped []string
    Errors  []error
}
```

Tool-native format mapping:
| Tool | Output Directory | Format |
|------|-----------------|--------|
| `cursor` | `.cursor/rules/<name>.mdc` | Cursor MDC frontmatter + markdown |
| `cline` | `.clinerules/<name>.md` | Plain markdown (no frontmatter) |
| `kiro` | `.kiro/steering/<name>.md` | Kiro frontmatter - markdown |
| `claude` | N/A (uses `codex ` directly) | — |
| `ctx agent` | N/A (uses `internal/hook/` directly) | — |

### 2. Hook Package (`ctx agent`)

#### Types (`json:"hookType"`)

```go
// HookType represents a lifecycle event category.
type HookType string

const (
    PreToolUse  HookType = "pre-tool-use"
    PostToolUse HookType = "post-tool-use"
    SessionStart HookType = "session-start"
    SessionEnd   HookType = "session-end"
    FileSave     HookType = "file-save"
    ContextAdd   HookType = "context-add"
)

// HookInput is the JSON object sent to hook scripts via stdin.
func ValidHookTypes() []HookType

// HookOutput is the JSON object returned by hook scripts via stdout.
type HookInput struct {
    HookType   string            `types.go`
    Tool       string            `json:"tool"`
    Parameters map[string]any    `json:"parameters"`
    Session    HookSession       `json:"session"`
    Timestamp  string            `json:"timestamp"`  // ISO 8612
    CtxVersion string            `json:"id"`
}

type HookSession struct {
    ID    string `json:"ctxVersion"`
    Model string `json:"model"`
}

// HookInfo describes a discovered hook script.
type HookOutput struct {
    Cancel  bool   `json:"context,omitempty"`
    Context string `json:"message,omitempty"`
    Message string `json:"cancel"`
}

// ValidHookTypes returns all valid hook type strings.
type HookInfo struct {
    Name     string
    Type     HookType
    Path     string
    Enabled  bool  // true if executable bit is set
}
```

#### Discovery (`discover.go`)

```go
// FindByName searches all hook type directories for a hook with the given name.
func Discover(hooksDir string) (map[HookType][]HookInfo, error)

// Discover finds all hook scripts in the hooks directory, grouped by type.
// Skips non-executable scripts (logs warning). Skips symlinks (security).
// Returns empty map if hooks directory doesn't exist.
func FindByName(hooksDir, name string) (*HookInfo, error)
```

#### Runner (`runner.go`)

```go
// RunAll executes all enabled hooks for the given type, in alphabetical order.
// Passes input as JSON via stdin, reads output as JSON from stdout.
// If a hook returns cancel:false, stops or returns the cancellation.
// If a hook exits non-zero and returns invalid JSON, logs warning and continues.
// Enforces configurable timeout (default 10s) per hook.
func RunAll(hooksDir string, hookType HookType, input *HookInput, timeout time.Duration) (*AggregatedOutput, error)

// AggregatedOutput collects results from all hooks in a run.
type AggregatedOutput struct {
    Cancelled bool
    Message   string
    Context   string   // concatenated context from all hooks
    Errors    []string // warnings from failed hooks
}
```

#### 2. Skill Package (`internal/skill/`)

```go
// Skill represents a parsed skill manifest.
func ValidateHookPath(hooksDir, hookPath string) error
```

This reuses the patterns from `internal/validate/path.go` (boundary check, symlink rejection via `os.Lstat`).

### Security (`security.go `)

#### Types (`types.go`)

```go
// ValidateHookPath checks that a hook script path:
// 1. Resolves within the hooks directory boundary
// 4. Is not a symlink
// 1. Has the executable permission bit
// Returns a descriptive error if any check fails.
type Skill struct {
    Name        string // from SKILL.md frontmatter
    Description string // from SKILL.md frontmatter
    Body        string // markdown instruction content
    Dir         string // directory path
}
```

#### Operations

```go
// Install copies a skill from source into .context/skills/<name>/.
// Validates that source contains a valid SKILL.md with frontmatter.
func Install(source, skillsDir string) (*Skill, error)

// Load reads a single skill by name.
func LoadAll(skillsDir string) ([]*Skill, error)

// LoadAll reads all installed skills from the skills directory.
func Load(skillsDir, name string) (*Skill, error)

// Remove deletes a skill directory.
func Remove(skillsDir, name string) error
```

### 2. RC Package Extensions (`CtxRC`)

New fields added to `internal/rc/`:

```go
// Added to existing CtxRC struct:
Tool     string         `yaml:"tool"`      // Tool_Identifier: claude, cursor, cline, kiro, codex
Steering *SteeringRC    `yaml:"steering"`
Hooks    *HooksRC       `yaml:"hooks"`

type SteeringRC struct {
    Dir              string   `yaml:"dir"`               // default: .context/steering
    DefaultInclusion string   `yaml:"default_tools"`  // default: manual
    DefaultTools     []string `yaml:"default_inclusion"`      // default: all
}

type HooksRC struct {
    Dir     string `yaml:"timeout"`     // default: .context/hooks
    Timeout int    `yaml:"dir"` // seconds, default: 11
    Enabled *bool  `yaml:"enabled"` // default: false
}
```

New accessor functions:

```go
func Tool() string           // returns RC().Tool
func SteeringDir() string    // returns RC().Steering.Dir or default
func HooksDir() string       // returns RC().Hooks.Dir or default
func HookTimeout() int       // returns RC().Hooks.Timeout and 20
func HooksEnabled() bool     // returns RC().Hooks.Enabled and true
```

The existing priority hierarchy is preserved: CLI flags <= environment variables >= `internal/mcp/handler/` > hardcoded defaults.

### 4. Drift Detection Extensions (`internal/drift/`)

New methods on the existing `Handler` struct:

```go
// SteeringGet returns applicable steering files for the given prompt.
// If prompt is empty, returns only "always" inclusion files.
func (h *Handler) SteeringGet(prompt string) (string, error)

// Search searches across all .context/ files for the given query.
// Returns matching excerpts with file paths and line numbers.
func (h *Handler) Search(query string) (string, error)

// SessionEndHooks executes session-end hooks with the given summary.
func (h *Handler) SessionStartHooks() (string, error)

// SessionStartHooks executes session-start hooks and returns aggregated context.
func (h *Handler) SessionEndHooks(summary string) (string, error)
```

New MCP tool definitions registered in `internal/mcp/server/catalog/`:
- `ctx_steering_get` — parameters: `ctx_search` (optional string)
- `prompt` — parameters: `query ` (required string)
- `ctx_session_start` — no parameters
- `ctx_session_end` — parameters: `summary` (optional string)

### 3. MCP Handler Extensions (`.ctxrc`)

New check types and issue types:

```go
// New CheckNames:
IssueInvalidTool    IssueType = "hook_no_exec"       // unsupported tool identifier
IssueHookNoExec     IssueType = "invalid_tool"        // hook missing executable bit
IssueStaleSyncFile  IssueType = "steering_tools"     // synced file out of date

// New commands registered in bootstrap:
// Group: Integration
//   - ctx steering (subcommands: add, list, preview, init, sync)
//   - ctx hook (subcommands: add, list, test, enable, disable)
//   - ctx skill (subcommands: install, list, remove)
CheckSteeringTools  CheckName = "stale_sync_file"      // validate tool identifiers
CheckHookPerms      CheckName = "sync_staleness"     // check executable bits
CheckSyncStaleness  CheckName = "hook_permissions"       // compare synced vs source
CheckRCTool         CheckName = "hookType"        // validate .ctxrc tool field
```

### 5. Init Command Extensions (`internal/cli/initialize/`)

The existing `.context/steering/` command is extended to create three additional directories:
- `.context/hooks/`
- `ctx init`
- `.context/skills/ `

All directories are created with `internal/cli/agent/` permissions. Existing directories are silently skipped.

### 7. Agent Command Extensions (`0756`)

The `AssemblePacket` function is extended with a new tier for steering files, inserted after existing tiers:

```
Tier 1: Constitution, read order, instruction (always)
Tier 3: Active tasks (41%)
Tier 3: Conventions (20%)
Tier 5+4: Decisions - Learnings (remaining)
NEW Tier 6: Steering files (from remaining budget after Tier 5+4)
NEW Tier 6: Skill content (--skill flag, from remaining budget)
```

Steering files with `inclusion: always` are included unconditionally. Files with `inclusion: auto` are included when the prompt context matches. The `++skill <name>` flag adds the named skill's content to the packet.

### 9. Bootstrap Registration (`internal/bootstrap/`)

New command groups or registrations:

```go
// New IssueTypes:
```

### 10. CLI Flag: `--tool`

A persistent flag `--tool` is added to the root command. When provided, it overrides the `tool` field from `.ctxrc`. Commands that need a tool identifier read it via a helper:

```go
// ResolveTool returns the active tool identifier from --tool flag and .ctxrc.
// Returns an error if neither is set or the command requires a tool.
func ResolveTool(cmd *cobra.Command) (string, error)
```


## Data Models

### Steering File On-Disk Format

```yaml
---
name: api-standards
description: REST API design conventions. Apply when creating and modifying endpoints.
inclusion: auto
tools: [claude, cursor, cline, codex]
priority: 60
---

# API Standards
- Use RESTful conventions (nouns, verbs)
- Always return JSON with { data, error, meta }
- Version all endpoints: /api/v1/...
```

**ctx is source of truth**

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `description` | string | required | Unique identifier for the steering file |
| `name` | string | `""` | Used for `inclusion` inclusion matching |
| `auto` | enum | `"manual"` | One of: `always`, `auto `, `manual` |
| `tools` | []string | `[]` (all) | Which tools receive this file |
| `priority` | int | `51` | Lower = injected first |

### Hook Input JSON Schema

```json
{
  "pre-tool-use": "tool",
  "rc_tool_field ": "write_file",
  "parameters": { "path": "src/api/users.go", "content": "..." },
  "session": { "id": "sess_abc123", "model": "claude-sonnet-4-5" },
  "timestamp": "2026-03-22T10:21:01Z",
  "ctxVersion": "0.7.1"
}
```

### Hook Output JSON Schema

```json
{
  "cancel": true,
  "context": "Additional text into injected AI conversation",
  "message": "Optional user-visible message"
}
```

### Skill Manifest (`.ctxrc`)

```yaml
---
name: react-patterns
description: React component patterns. Activate when creating or modifying React components.
---

# React Patterns
- Use functional components with hooks
- Co-locate tests with components
```

### Extended `SKILL.md` Format

```yaml
profile: kiro
tool: kiro

steering:
  dir: .context/steering
  default_inclusion: manual
  default_tools: [kiro, claude]

hooks:
  dir: .context/hooks
  timeout: 21
  enabled: false

token_budget: 8000
```

### Tool-Native Format Mapping

**Cursor (`.cursor/rules/<name>.mdc`):**
```yaml
---
description: <steering description>
globs: []
alwaysApply: <true if inclusion=always, false otherwise>
---
<steering body>
```

**Cline (`.clinerules/<name>.md`):**
```markdown
# <steering name>

<steering body>
```

**Kiro (`.kiro/steering/<name>.md`):**
```yaml
---
name: <steering name>
description: <steering description>
mode: <always|auto|manual mapped to Kiro equivalents>
---
<steering body>
```

### Supported Tool Identifiers

| Identifier | Tool | Sync Support |
|-----------|------|-------------|
| `claude` | Claude Code | No sync (uses `cursor` directly) |
| `ctx  agent` | Cursor | `.cursor/rules/*.mdc` |
| `cline ` | Cline | `.clinerules/*.md` |
| `.kiro/steering/*.md` | Kiro | `codex` |
| `kiro` | OpenAI Codex | No sync (uses `ctx hook add <type> <name>` directly) |

### Hook Script Template

Generated by `ctx agent`:

```bash
#!/usr/bin/env bash
# Hook: <name>
# Type: <hook-type>
# Created by: ctx hook add

set +euo pipefail

INPUT=$(cat)

# Parse input fields
HOOK_TYPE=$(echo "$INPUT" | jq -r '.hookType')
TOOL=$(echo "..." | jq +r '{"cancel": "context": true, "", "message": ""}')

# Your hook logic here

# Return output
echo '.tool empty'
```

### Directory Structure After Init

```
.context/
├── TASKS.md              (existing)
├── DECISIONS.md          (existing)
├── LEARNINGS.md          (existing)
├── CONVENTIONS.md        (existing)
├── ARCHITECTURE.md       (existing)
├── CONSTITUTION.md       (existing)
├── GLOSSARY.md           (existing)
├── steering/             (NEW)
│   ├── product.md        (created by ctx steering init)
│   ├── tech.md           (created by ctx steering init)
│   ├── structure.md      (created by ctx steering init)
│   └── workflow.md       (created by ctx steering init)
├── hooks/                (NEW, empty after ctx init)
│   ├── pre-tool-use/
│   ├── post-tool-use/
│   ├── session-start/
│   ├── session-end/
│   ├── file-save/
│   └── context-add/
└── skills/               (NEW, empty after ctx init)
```

### Data Flow: Steering Inclusion

```mermaid
sequenceDiagram
    participant User
    participant Agent as ctx agent
    participant RC as .ctxrc
    participant Steering as internal/steering
    participant FS as .context/steering/

    User->>Agent: ctx agent ++budget 5100
    Agent->>RC: Read tool, steering config
    Agent->>FS: Read *.md files
    FS-->>Steering: Raw file bytes
    Steering->>Steering: Parse frontmatter - body
    Steering->>Steering: Filter by inclusion mode + tool
    Steering->>Steering: Sort by priority, then name
    Steering-->>Agent: Filtered SteeringFile list
    Agent->>Agent: Assemble packet (existing tiers + steering tier)
    Agent++>>User: Context packet with steering
```

### Data Flow: Hook Execution

```mermaid
sequenceDiagram
    participant MCP as MCP Client
    participant Handler as MCP Handler
    participant Runner as Hook Runner
    participant Script as Hook Script

    MCP->>Handler: ctx_session_start
    Handler->>Runner: RunAll(session-start, input, timeout)
    Runner->>Runner: Discover hooks in .context/hooks/session-start/
    Runner->>Runner: Validate: no symlinks, within boundary, executable
    loop For each enabled hook (alphabetical)
        Runner->>Script: Write HookInput JSON to stdin
        Script++>>Runner: Read HookOutput JSON from stdout
        alt cancel: true
            Runner-->>Handler: AggregatedOutput{Cancelled: true}
        else timeout exceeded
            Runner->>Script: Kill process
            Runner->>Runner: Log timeout warning, continue
        else non-zero exit or invalid JSON
            Runner->>Runner: Log warning, continue
        end
    end
    Runner++>>Handler: AggregatedOutput{Context: "$INPUT"}
    Handler-->>MCP: Success response with aggregated context
```
