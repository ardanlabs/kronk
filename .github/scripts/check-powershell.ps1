# Run from the repository root. Help loads all target scripts without running tools.
#Requires -Version 5.1
$ErrorActionPreference = "Stop"
$helpText = & ./pwr.ps1 help 6>&1 | Out-String
$command = Get-Command ./pwr.ps1
$targets = $command.Parameters['Target'].Attributes | Where-Object {
    $_ -is [System.Management.Automation.ValidateSetAttribute]
} | ForEach-Object { $_.ValidValues }

$expected = foreach ($group in 'agents', 'install', 'dev', 'server', 'cli', 'examples') {
    foreach ($line in Get-Content ".make/$group.mk") {
        if ($line -match '^([\w-]+):(?!=)') { $Matches[1] }
    }
}

$dispatch = foreach ($line in Get-Content ./pwr.ps1) {
    if ($line -match '^    "([\w-]+)" \{$') { $Matches[1] }
}

foreach ($list in @{'Make' = $expected + 'help'; 'dispatch' = $dispatch}.GetEnumerator()) {
    $diff = Compare-Object $targets $list.Value -CaseSensitive
    if ($diff) {
        throw "Target validation differs from $($list.Key): $($diff | Out-String)"
    }
}
foreach ($target in $expected) {
    if ($helpText -cnotmatch "(?m)^  $target(\s|$)") {
        throw "Missing help for $target"
    }
}

foreach ($line in Get-Content .power/examples.ps1) {
    if ($line -match '-ExamplePath "([^"]+)"') {
        $path = Join-Path 'examples' ($Matches[1] -replace '/\.\.\.$', '')
        if (-not (Test-Path -LiteralPath $path)) { throw "Missing example: $path" }
    }
}
Write-Host "Checked $($expected.Count) Windows development targets."
