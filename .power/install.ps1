# ==============================================================================
# Setup

# Configure git to use project hooks so pre-commit runs for all developers.
# ./pwr.ps1 setup
function Set-UpRepository {
    Invoke-InDirectory -Path $RepoRoot -Action {
        git config core.hooksPath .githooks
        Assert-NativeCommandSucceeded -Command "git"
    }
}

# ==============================================================================
# Install

# Install the required Go development tools.
# ./pwr.ps1 install-gotooling
function Install-GoTooling {
    Invoke-InDirectory -Path $RepoRoot -Action {
        go install honnef.co/go/tools/cmd/staticcheck@latest
        Assert-NativeCommandSucceeded -Command "go"

        go install golang.org/x/vuln/cmd/govulncheck@latest
        Assert-NativeCommandSucceeded -Command "go"

        go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
        Assert-NativeCommandSucceeded -Command "go"

        go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
        Assert-NativeCommandSucceeded -Command "go"

        go install github.com/nix-community/gomod2nix@latest
        Assert-NativeCommandSucceeded -Command "go"
    }
}

# Install the required Windows development tools with WinGet.
# ./pwr.ps1 install-tooling
function Install-Tooling {
    Install-WingetPackage -Id "Google.Protobuf"
    Install-WingetPackage -Id "fullstorydev.grpcurl"
    Install-WingetPackage -Id "OpenJS.NodeJS.LTS"
    Install-WingetPackage -Id "BurntSushi.ripgrep.MSVC"
    Install-WingetPackage -Id "Gyan.FFmpeg"
}

# Install the Kronk CLI.
# ./pwr.ps1 install-kronk
function Install-Kronk {
    Invoke-InDirectory -Path $RepoRoot -Action {
        go install ./cmd/kronk
        Assert-NativeCommandSucceeded -Command "go"
    }
}

# Use this to install llama.cpp, whisper.cpp, and stable-diffusion.cpp at their
# pinned versions.
# ./pwr.ps1 install-libraries
function Install-Libraries {
    Install-Kronk

    Write-Section "INSTALL LLAMA LIBRARIES (pinned)"
    Invoke-KronkCli -CommandArguments @("libs", "--local")
    Write-Host

    Write-Section "INSTALL WHISPER LIBRARIES (pinned)"
    Invoke-KronkCli -CommandArguments @("bucky", "libs", "--local")
    Write-Host

    Write-Section "INSTALL STABLE DIFFUSION LIBRARIES (pinned)"
    Invoke-KronkCli -CommandArguments @("malina", "libs", "--local")
    Write-Host
}

# Use this to install the test GH models.
# ./pwr.ps1 install-test-gh-models
function Install-TestGhModels {
    param([switch]$SkipKronkInstall)

    if (-not $SkipKronkInstall) {
        Install-Kronk
    }

    Write-Section "INSTALL MODELS"
    Install-ModelList ".github/test-models.txt"
}

# Match .github/scripts/pull-models.sh without requiring Bash on Windows.
function Install-ModelList {
    param([string]$ListPath)

    foreach ($line in Get-Content (Join-Path $RepoRoot $ListPath)) {
        $entry = ($line -replace '#.*$', '').Trim()
        if (-not $entry) { continue }

        $fields = $entry -split '\s+'
        if ($fields[0] -eq "bucky" -and $fields.Count -eq 2) {
            Install-BuckyModel $fields[1]
        }
        elseif ($fields[0] -eq "malina" -and $fields.Count -eq 2) {
            Install-MalinaModel $fields[1]
        }
        elseif ($fields[0] -eq "kronk" -and $fields.Count -eq 2) {
            Install-KronkModel $fields[1]
        }
        elseif ($fields[0] -eq "kronk" -and $fields.Count -eq 4) {
            Install-KronkModel $fields[1] -DraftMethod $fields[2] -Draft $fields[3]
        }
        else {
            throw "Invalid model entry in ${ListPath}: $line"
        }
    }
}

# Use this to install the test models.
# ./pwr.ps1 install-test-models
function Install-TestModels {
    param([switch]$SkipKronkInstall)

    if (-not $SkipKronkInstall) {
        Install-Kronk
    }

    Write-Section "INSTALL KRONK MODELS"
    Install-ModelList ".make/models-test.txt"
    Install-SpeakModels -SkipKronkInstall

    Write-Section "INSTALL BUCKY MODELS"
    Install-BuckyModels
}

function Install-BuckyModels {
    foreach ($model in Get-Content (Join-Path $RepoRoot ".make/models-bucky.txt")) {
        Install-BuckyModel $model
    }
}

# ./pwr.ps1 install-speak-models
function Install-SpeakModels {
    param([switch]$SkipKronkInstall)

    if (-not $SkipKronkInstall) {
        Install-Kronk
    }
    Write-Section "INSTALL SPEECH MODELS"
    foreach ($model in Get-Content (Join-Path $RepoRoot ".make/models-speech.txt")) {
        Install-KronkModel $model
    }
}

# ./pwr.ps1 install-test-decision
function Install-TestDecision {
    Install-Kronk
    Write-Section "INSTALL DECISION LIBRARIES AND MODELS"
    Invoke-WithEnvironment -Remove $LocalTestEnvironmentOverrides -Action {
        Invoke-KronkCli -CommandArguments @("libs", "--local")
        foreach ($model in Get-Content (Join-Path $RepoRoot ".make/models-decision.txt")) {
            Install-KronkModel $model
        }
    }
}

# ./pwr.ps1 install-test-malina
function Install-TestMalina {
    Install-Kronk

    Write-Section "INSTALL STABLE DIFFUSION LIBRARIES"
    Invoke-KronkCli -CommandArguments @("malina", "libs", "--local")
    Write-Host

    Write-Section "INSTALL MALINA TEST MODELS"
    foreach ($model in Get-Content (Join-Path $RepoRoot ".make/models-malina.txt")) {
        Install-MalinaModel $model
    }
}

# Use this to install models for the class.
# ./pwr.ps1 install-class-models
function Install-ClassModels {
    Install-Kronk

    Write-Section "INSTALL MODELS"
    Install-ModelList ".make/models-class.txt"
}

# Install the Docker images.
# ./pwr.ps1 install-docker
function Install-DockerImages {
    $images = @(
        $OpenWebUiImage,
        $GrafanaImage,
        $PrometheusImage,
        $TempoImage,
        $LokiImage,
        $AlloyImage
    )

    $processes = foreach ($image in $images) {
        $process = Start-Process -FilePath "docker" -ArgumentList @("pull", $image) -NoNewWindow -PassThru

        # Cache the handle before a fast process exits so Windows PowerShell 5.1
        # can reliably populate ExitCode after WaitForExit.
        $null = $process.Handle
        $process
    }

    foreach ($process in $processes) {
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) {
            throw "docker pull exited with code $($process.ExitCode)"
        }
    }
}
