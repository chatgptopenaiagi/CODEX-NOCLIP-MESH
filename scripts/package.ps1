#requires -Version 7.0
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$project = Split-Path -Parent $PSScriptRoot
Push-Location $project
try {
    $distDir = Join-Path $project 'dist'
    [void][IO.Directory]::CreateDirectory($distDir)
    $binary = Join-Path $distDir 'codex-noclip.exe'
    go build -buildvcs=false -trimpath -ldflags='-s -w' -o $binary .
    $version = & $binary version
    $archive = Join-Path $distDir "codex-noclip-$version-windows-amd64.zip"
    if ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64') {
        throw 'This recipe packages the Windows x64 build.'
    }
    $temporary = "$archive.$([guid]::NewGuid()).tmp"
    $zip = [IO.Compression.ZipFile]::Open($temporary, 'Create')
    function Add-Entry([string]$Source, [string]$EntryName) {
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $zip, $Source, $EntryName.Replace('\','/'), [IO.Compression.CompressionLevel]::Optimal)
    }
    try {
        Add-Entry $binary 'codex-noclip.exe'
        foreach ($name in 'README.md','LICENSE') { Add-Entry (Join-Path $project $name) $name }
        foreach ($doc in Get-ChildItem docs -File -Recurse) {
            Add-Entry $doc.FullName ([IO.Path]::GetRelativePath($project,$doc.FullName))
        }
        Add-Entry (Join-Path (go env GOROOT) 'LICENSE') 'notices/go/LICENSE'
        $modules = go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Dir}}{{end}}{{end}}' . |
            Where-Object { $_ } | Sort-Object -Unique
        foreach ($module in $modules) {
            $moduleName,$moduleDir = $module.Split('|',2)
            foreach ($notice in Get-ChildItem -LiteralPath $moduleDir -File |
                    Where-Object Name -Match '^(LICENSE|LICENCE|COPYING|NOTICE)([.-].*)?$') {
                Add-Entry $notice.FullName "notices/$moduleName/$($notice.Name)"
            }
        }
    } finally { $zip.Dispose() }
    [IO.File]::Move($temporary,$archive,$true)
    $sums = foreach ($file in $binary,$archive) {
        "$( (Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash.ToLowerInvariant() )  $([IO.Path]::GetFileName($file))"
    }
    $sums | Set-Content -LiteralPath (Join-Path $distDir 'SHA256SUMS.txt') -Encoding utf8NoBOM
    $sums
} finally { Pop-Location }
