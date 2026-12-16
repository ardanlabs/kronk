# ==============================================================================
# Agents - Default bundle

# Install the OpenCode v2 bundle.
# Like the Make targets, this overwrites config files and replaces the skills tree.
# ./pwr.ps1 agents-default-opencode
function Install-OpenCodeBundle {
    $source = Join-Path $RepoRoot ".agents/default"
    $destination = Join-Path $HOME ".config/opencode"

    New-Item -ItemType Directory -Path $destination -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $source "opencode/opencode.jsonc") -Destination (Join-Path $destination "opencode.jsonc") -Force
    Copy-Item -LiteralPath (Join-Path $source "opencode/tui.jsonc") -Destination (Join-Path $destination "tui.jsonc") -Force
    Copy-Item -LiteralPath (Join-Path $source "opencode/auth.json") -Destination (Join-Path $destination "auth.json") -Force
    Copy-Item -LiteralPath (Join-Path $source "AGENTS.md") -Destination (Join-Path $destination "AGENTS.md") -Force

    $skills = Join-Path $destination "skills"
    if (Test-Path -LiteralPath $skills) {
        Remove-Item -LiteralPath $skills -Recurse -Force
    }
    Copy-Item -LiteralPath (Join-Path $source "skills") -Destination $skills -Recurse -Force
}
