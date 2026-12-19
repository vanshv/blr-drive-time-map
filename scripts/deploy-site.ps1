#requires -Version 5.1
<#
.SYNOPSIS
Build docs/ and publish it from this repository's main branch via GitHub Pages.

.DESCRIPTION
Runs `go run ./cmd/buildsite`, stages docs/, commits any changes on main, and
pushes origin main. GitHub Pages serves this repository's docs/ folder
(Settings -> Pages -> main /docs).

Requires: Go and git with GitHub credentials. Run from a clean main checkout;
the script refuses to run on another branch or with uncommitted tracked
changes. Untracked ignored inputs under data/ are fine.
#>
[CmdletBinding()]
param(
    [string]$Remote = "origin",
    [string]$Branch = "main"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
if (Get-Variable -Name PSNativeCommandUseErrorActionPreference -ErrorAction SilentlyContinue) {
    $PSNativeCommandUseErrorActionPreference = $false
}

function Assert-ExitCode {
    param([string]$What)
    if ($LASTEXITCODE -ne 0) {
        throw "$What failed (exit code $LASTEXITCODE)."
    }
}

foreach ($tool in @("go", "git")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        throw "Required command '$tool' was not found on PATH."
    }
}

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $current = (& git rev-parse --abbrev-ref HEAD).Trim()
    Assert-ExitCode "git rev-parse --abbrev-ref HEAD"
    if ($current -ne $Branch) {
        throw "deploy-site.ps1 must run on '$Branch' (currently '$current')."
    }

    $dirty = @(& git status --porcelain --untracked-files=no)
    Assert-ExitCode "git status"
    if ($dirty.Count -gt 0) {
        throw "Working tree has uncommitted tracked changes; commit or stash them before deploying."
    }

    Write-Host "Building site ..."
    & go run ./cmd/buildsite
    Assert-ExitCode "go run ./cmd/buildsite"

    & git add -A -- docs
    Assert-ExitCode "git add docs"

    & git diff --cached --quiet -- docs
    $docsChanged = ($LASTEXITCODE -ne 0)
    if ($docsChanged) {
        $stamp = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
        & git commit -m "Deploy site $stamp"
        Assert-ExitCode "git commit docs/"
        Write-Host "Committed docs/ changes."
    } else {
        Write-Host "docs/ is unchanged; nothing to commit."
    }

    & git push $Remote "${Branch}:${Branch}"
    Assert-ExitCode "git push $Remote ${Branch}:${Branch}"

    $remoteUrl = (& git remote get-url $Remote).Trim()
    if ($remoteUrl -match 'github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?$') {
        $pagesUrl = "https://{0}.github.io/{1}/" -f $Matches[1].ToLowerInvariant(), $Matches[2].ToLowerInvariant()
        Write-Host "Pushed $Branch to $Remote. GitHub Pages (docs/): $pagesUrl"
    } else {
        Write-Host "Pushed $Branch to $Remote (GitHub Pages serves docs/)."
    }
} finally {
    Pop-Location
}
