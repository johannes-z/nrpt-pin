# Creates the next release: updates CHANGELOG.md, commits it, tags it and pushes.
# Pushing the tag starts the GitHub release workflow, which builds and publishes the binaries.
param(
    # Explicit version such as v1.0.0; by default git-cliff derives it from the Conventional Commits since the last tag.
    [string]$Version,
    [switch]$NoPush
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

function Invoke-Native {
    param([Parameter(Mandatory)][string]$Exe, [string[]]$Arguments)
    & $Exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Exe $($Arguments -join ' ') failed with exit code $LASTEXITCODE" }
}

if (git status --porcelain) { throw 'The working tree has uncommitted changes.' }
$branch = git branch --show-current

Invoke-Native go @('vet', './...')
Invoke-Native go @('test', './...')

if (-not $Version) {
    $Version = (git cliff --bumped-version).Trim()
    if ($LASTEXITCODE -ne 0) { throw 'git cliff --bumped-version failed.' }
}
if ($Version -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$') { throw "'$Version' is not a version like v1.2.3." }
if (git tag --list $Version) { throw "Tag $Version already exists." }

$answer = Read-Host "Release $Version from branch '$branch'? [y/N]"
if ($answer -ne 'y') { Write-Host 'Aborted.'; exit 1 }

Invoke-Native git @('cliff', '--tag', $Version, '--output', 'CHANGELOG.md')
Invoke-Native git @('add', 'CHANGELOG.md')
Invoke-Native git @('commit', '--message', "chore(release): $Version")
Invoke-Native git @('tag', '--annotate', $Version, '--message', $Version)

if ($NoPush) {
    Write-Host "Created $Version locally. Publish it with: git push --atomic origin HEAD $Version"
    exit 0
}
Invoke-Native git @('push', '--atomic', 'origin', 'HEAD', $Version)
Write-Host "Pushed $Version. The release workflow now builds and publishes it."
