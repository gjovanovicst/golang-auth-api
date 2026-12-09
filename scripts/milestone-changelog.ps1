#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Drafts a Keep a Changelog section from the issues closed in a milestone.

.DESCRIPTION
    Reads every issue in a GitHub milestone and groups it by label into the
    CHANGELOG sections the project uses (Added, Changed, Fixed, Security,
    Documentation). Every entry carries its issue number so the changelog can be
    traced back to the milestone that shipped it.

    The output is a *draft*: paste it under `## [Unreleased]`, edit the wording,
    and keep the issue links. `skip-changelog` issues are ignored.

    Label mapping:
      feature, enhancement        -> Added
      improvement, breaking       -> Changed
      bug                         -> Fixed
      security                    -> Security
      docs, documentation         -> Documentation
      skip-changelog              -> ignored

.PARAMETER Milestone
    Milestone title, for example "v1.1.0 — Integrations".

.PARAMETER Version
    Released version. Inferred from the milestone title when omitted.

.PARAMETER Repo
    owner/repo. Defaults to the current repository.

.PARAMETER State
    Issue state to read: closed (default), open or all.

.PARAMETER Date
    Release date for the section header. Defaults to today (yyyy-MM-dd).

.PARAMETER NoHeader
    Omit the "## [X.Y.Z] - YYYY-MM-DD" line, for pasting under [Unreleased].

.PARAMETER OutFile
    Write the markdown to this file instead of stdout.

.EXAMPLE
    ./scripts/milestone-changelog.ps1 -Milestone "v1.1.0 — Integrations"

.EXAMPLE
    ./scripts/milestone-changelog.ps1 -Milestone "v1.1.0 — Integrations" -NoHeader -OutFile draft.md
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Milestone,

    [string]$Version = "",
    [string]$Repo = "",
    [ValidateSet('closed', 'open', 'all')]
    [string]$State = 'closed',
    [string]$Date = (Get-Date -Format 'yyyy-MM-dd'),
    [switch]$NoHeader,
    [string]$OutFile = ""
)

$ErrorActionPreference = 'Stop'

if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
    throw "GitHub CLI (gh) is required."
}

if ([string]::IsNullOrWhiteSpace($Repo)) {
    $Repo = (gh repo view --json nameWithOwner --jq '.nameWithOwner').Trim()
    if ([string]::IsNullOrWhiteSpace($Repo)) {
        throw "Could not determine the repository. Pass -Repo owner/repo."
    }
}

if ([string]::IsNullOrWhiteSpace($Version)) {
    if ($Milestone -match 'v?(\d+\.\d+\.\d+)') {
        $Version = $Matches[1]
    }
    else {
        throw "Cannot infer a version from milestone '$Milestone'. Pass -Version X.Y.Z."
    }
}

$issues = @(gh issue list --repo $Repo --milestone $Milestone --state $State --limit 500 --json number,title,labels,url | ConvertFrom-Json)

if ($issues.Count -eq 0) {
    throw "No issues found for milestone '$Milestone' (state: $State)."
}

# Section order follows Keep a Changelog.
$sections = [ordered]@{
    'Added'         = [System.Collections.Generic.List[string]]::new()
    'Changed'       = [System.Collections.Generic.List[string]]::new()
    'Fixed'         = [System.Collections.Generic.List[string]]::new()
    'Security'      = [System.Collections.Generic.List[string]]::new()
    'Documentation' = [System.Collections.Generic.List[string]]::new()
}

function Resolve-Section {
    param([string[]]$Labels)

    if ($Labels -contains 'skip-changelog') { return $null }
    if ($Labels -contains 'security') { return 'Security' }
    if ($Labels -contains 'bug') { return 'Fixed' }
    if (($Labels -contains 'docs') -or ($Labels -contains 'documentation')) { return 'Documentation' }
    if (($Labels -contains 'feature') -or ($Labels -contains 'enhancement')) { return 'Added' }
    if (($Labels -contains 'improvement') -or ($Labels -contains 'breaking')) { return 'Changed' }

    # Anything untriaged still has to show up somewhere.
    return 'Changed'
}

function Format-Title {
    param([string]$Title)

    $clean = $Title -replace '^(feat|fix|chore|docs|test|ci|security|refactor|perf|build)(\([^)]+\))?:\s*', ''
    if ($clean.Length -eq 0) { return $Title }

    return $clean.Substring(0, 1).ToUpperInvariant() + $clean.Substring(1)
}

$skipped = 0

foreach ($issue in ($issues | Sort-Object number)) {
    $labels = @($issue.labels | ForEach-Object { $_.name })
    $section = Resolve-Section -Labels $labels

    if ($null -eq $section) {
        $skipped++
        Write-Verbose "Skipping #$($issue.number) (skip-changelog)"
        continue
    }

    $title = Format-Title -Title $issue.title
    $sections[$section].Add("- $title ([#$($issue.number)]($($issue.url)))")
}

$sb = [System.Text.StringBuilder]::new()

if (-not $NoHeader) {
    [void]$sb.AppendLine("## [$Version] - $Date")
    [void]$sb.AppendLine()
}

foreach ($name in $sections.Keys) {
    $entries = $sections[$name]
    if ($entries.Count -eq 0) { continue }

    [void]$sb.AppendLine("### $name")
    foreach ($entry in $entries) { [void]$sb.AppendLine($entry) }
    [void]$sb.AppendLine()
}

$markdown = $sb.ToString().TrimEnd() + [Environment]::NewLine
$total = ($sections.Values | ForEach-Object { $_.Count } | Measure-Object -Sum).Sum

if ([string]::IsNullOrWhiteSpace($OutFile)) {
    Write-Output $markdown
}
else {
    Set-Content -Path $OutFile -Value $markdown -Encoding utf8NoBOM
    Write-Host "Wrote $total entries to $OutFile"
}

Write-Host ("Milestone '{0}': {1} issue(s), {2} changelog entr(ies), {3} skipped." -f `
        $Milestone, $issues.Count, $total, $skipped)
