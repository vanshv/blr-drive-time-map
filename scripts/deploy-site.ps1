#requires -Version 5.1
<#
.SYNOPSIS
Build docs/ and publish its contents to the public GitHub Pages repository.

.DESCRIPTION
Runs `go run ./cmd/buildsite`, copies the CONTENTS of docs/ into a fresh
temporary git repository, force-pushes branch main to the public site repo
(default vanshv/blr-drive-time-map-site), enables Pages from main / via the
GitHub API, and prints the public URL. Idempotent: creates the repo if it is
missing, makes it public if needed, force-pushes the site branch, and updates
the Pages source only when it is not already main /.

Requires: go, git with GitHub credentials (Git Credential Manager), and an
authenticated `gh` with repo scope. Run from anywhere; the script cd's to the
source repository root (the parent of scripts/).
#>
[CmdletBinding()]
param(
    [string]$SiteRepo = "vanshv/blr-drive-time-map-site",
    [string]$Branch = "main"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
# Expected non-zero exits (e.g. GET /pages 404 before Pages exists) are handled
# via $LASTEXITCODE; keep PowerShell 7 from turning native stderr into a throw.
if (Get-Variable -Name PSNativeCommandUseErrorActionPreference -ErrorAction SilentlyContinue) {
    $PSNativeCommandUseErrorActionPreference = $false
}

function Assert-ExitCode {
    param([string]$What)
    if ($LASTEXITCODE -ne 0) {
        throw "$What failed (exit code $LASTEXITCODE)."
    }
}

# Runs a native command whose non-zero exit and stderr are expected outcomes
# (for example a GET that 404s before the repository or Pages site exists).
# Windows PowerShell 5.1 turns redirected native stderr into a terminating
# error while $ErrorActionPreference is Stop, so relax it for the call.
function Invoke-Captured {
    param(
        [Parameter(Mandatory = $true)][string]$Command,
        [Parameter(ValueFromRemainingArguments = $true)][string[]]$Arguments
    )
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $lines = & $Command @Arguments 2>&1
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previous
    }
    return [pscustomobject]@{ Output = ($lines | Out-String); ExitCode = $code }
}

foreach ($tool in @("go", "gh", "git")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        throw "Required command '$tool' was not found on PATH."
    }
}

if ($SiteRepo -notmatch '^[^/]+/[^/]+$') {
    throw "SiteRepo must be owner/name, got '$SiteRepo'."
}

$root = Split-Path -Parent $PSScriptRoot
$docs = Join-Path $root "docs"
$owner, $repoName = $SiteRepo.Split("/")
$pagesUrl = "https://{0}.github.io/{1}/" -f $owner.ToLowerInvariant(), $repoName.ToLowerInvariant()

Push-Location $root
try {
    & gh auth status 2>$null | Out-Null
    Assert-ExitCode "gh auth status (run 'gh auth login' first)"

    Write-Host "Building site ..."
    & go run ./cmd/buildsite
    Assert-ExitCode "go run ./cmd/buildsite"

    foreach ($rel in @(
        "index.html", "app.js", "worker.js", "app.css", "style.json",
        "blr-mask.geojson", "blr-boundary.geojson",
        "core.wasm", "wasm_exec.js", ".nojekyll",
        "data/graph.bin.gz", "data/model.json", "data/venues.json", "data/parity.json"
    )) {
        if (-not (Test-Path -LiteralPath (Join-Path $docs $rel))) {
            throw "Missing built file docs/$rel (buildsite did not produce the expected site)."
        }
    }

    # Ensure the public site repository exists and is public.
    $repoResult = Invoke-Captured gh api "repos/$SiteRepo"
    if ($repoResult.ExitCode -ne 0) {
        Write-Host "Creating public repository $SiteRepo ..."
        & gh repo create $SiteRepo --public --description "Static site for blr drive time map" | Out-Host
        Assert-ExitCode "gh repo create $SiteRepo"
    } else {
        $repoInfo = $repoResult.Output | ConvertFrom-Json
        $visibility = ""
        if ($repoInfo -and ($repoInfo.PSObject.Properties.Name -contains "visibility")) {
            $visibility = [string]$repoInfo.visibility
        }
        if ($visibility -ne "public") {
            Write-Host "Making $SiteRepo public ..."
            & gh api --method PATCH "repos/$SiteRepo" -F private=false | Out-Null
            Assert-ExitCode "make $SiteRepo public"
        }
    }

    # Publish docs/ CONTENTS to a fresh temp repo and force-push main.
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("blr-site-deploy-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Get-ChildItem -LiteralPath $docs -Force | ForEach-Object {
            Copy-Item -LiteralPath $_.FullName -Destination $tmp -Recurse -Force
        }
        Push-Location $tmp
        try {
            & git init -q
            Assert-ExitCode "git init"
            & git checkout -q -B $Branch
            Assert-ExitCode "git checkout -B $Branch"

            $userName = (& git config --get user.name 2>$null | Select-Object -First 1)
            $userEmail = (& git config --get user.email 2>$null | Select-Object -First 1)
            if ([string]::IsNullOrWhiteSpace([string]$userName)) { $userName = $owner }
            if ([string]::IsNullOrWhiteSpace([string]$userEmail)) { $userEmail = "$owner@users.noreply.github.com" }
            & git config user.name ([string]$userName)
            Assert-ExitCode "git config user.name"
            & git config user.email ([string]$userEmail)
            Assert-ExitCode "git config user.email"

            & git add -A
            Assert-ExitCode "git add -A"
            $stamp = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
            & git commit -q -m "Deploy site $stamp"
            Assert-ExitCode "git commit"

            $remote = "https://github.com/$SiteRepo.git"
            & git push --force $remote "${Branch}:${Branch}"
            Assert-ExitCode "git push --force $remote ${Branch}:${Branch} (check Git Credential Manager login)"
        } finally {
            Pop-Location
        }
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    # Make main the default branch (first push to a new repo may not).
    & gh api --method PATCH "repos/$SiteRepo" -f "default_branch=$Branch" | Out-Null
    Assert-ExitCode "set default branch $Branch"

    # Enable or update GitHub Pages to deploy from main / (root).
    $pagesResult = Invoke-Captured gh api "repos/$SiteRepo/pages"
    $pagesExists = ($pagesResult.ExitCode -eq 0)
    $pagesRaw = $pagesResult.Output
    $sourceOK = $false
    if ($pagesExists -and -not [string]::IsNullOrWhiteSpace($pagesRaw)) {
        try {
            $pages = $pagesRaw | ConvertFrom-Json
            if ($pages -and ($pages.PSObject.Properties.Name -contains "source") -and $null -ne $pages.source) {
                $src = $pages.source
                $names = @($src.PSObject.Properties.Name)
                if (($names -contains "branch") -and ($names -contains "path")) {
                    $sourceOK = (([string]$src.branch -eq $Branch) -and ([string]$src.path -eq "/"))
                }
            }
        } catch {
            $sourceOK = $false
        }
    }

    if (-not $sourceOK) {
        $payloadPath = Join-Path ([System.IO.Path]::GetTempPath()) ("blr-pages-" + [guid]::NewGuid().ToString("N") + ".json")
        try {
            $payload = @{ source = @{ branch = $Branch; path = "/" } } | ConvertTo-Json -Depth 4 -Compress
            [System.IO.File]::WriteAllText($payloadPath, $payload, (New-Object System.Text.UTF8Encoding($false)))
            if ($pagesExists) {
                Write-Host "Updating Pages source to $Branch / ..."
                & gh api --method PUT "repos/$SiteRepo/pages" --input $payloadPath | Out-Null
                Assert-ExitCode "gh api PUT pages"
            } else {
                Write-Host "Enabling GitHub Pages from $Branch / ..."
                & gh api --method POST "repos/$SiteRepo/pages" --input $payloadPath | Out-Null
                Assert-ExitCode "gh api POST pages"
            }
        } finally {
            Remove-Item -LiteralPath $payloadPath -Force -ErrorAction SilentlyContinue
        }
    } else {
        Write-Host "GitHub Pages already configured from $Branch /."
    }

    $apiResult = Invoke-Captured gh api "repos/$SiteRepo/pages" --jq ".html_url"
    $apiUrl = $null
    if ($apiResult.ExitCode -eq 0) {
        $apiUrl = ($apiResult.Output -split "`r?`n" | Select-Object -First 1)
    }
    if (-not [string]::IsNullOrWhiteSpace([string]$apiUrl)) {
        $pagesUrl = ([string]$apiUrl).Trim()
        if (-not $pagesUrl.EndsWith("/")) { $pagesUrl += "/" }
    }
    Write-Host "Deployed $SiteRepo ($Branch, contents of docs/ at repo root)."
    Write-Host "Pages URL: $pagesUrl"
} finally {
    Pop-Location
}
