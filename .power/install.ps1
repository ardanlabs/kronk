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
    foreach ($line in Get-Content (Join-Path $RepoRoot ".github/test-models.txt")) {
        $entry = ($line -replace '#.*$', '').Trim()
        if (-not $entry) { continue }

        $fields = $entry -split '\s+'
        if ($fields[0] -eq "bucky" -and $fields.Count -eq 2) {
            Install-BuckyModel $fields[1]
        }
        elseif ($fields[0] -eq "kronk" -and $fields.Count -eq 2) {
            Install-KronkModel $fields[1]
        }
        elseif ($fields[0] -eq "kronk" -and $fields.Count -eq 4) {
            Install-KronkModel $fields[1] -DraftMethod $fields[2] -Draft $fields[3]
        }
        else {
            throw "Invalid GitHub model entry: $line"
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
    Install-KronkModel "unsloth/Qwen3-0.6B-Q8_0"
    Install-KronkModel "unsloth/Qwen3.5-0.8B-Q8_0"
    Install-KronkModel "mradermacher/Qwopus3.5-4B-Coder.Q4_K_M"
    Install-KronkModel "unsloth/LFM2-700M-Q8_0"
    Install-KronkModel "unsloth/gemma-4-26B-A4B-it-UD-Q4_K_M"
    Install-KronkModel "unsloth/Qwen3.6-35B-A3B-MTP-GGUF:UD-Q2_K_XL"
    Install-KronkModel "unsloth/Qwen4-35B-A3B-UD-Q2_K_XL"
    $dflash = "https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf"
    Install-KronkModel "ggml-org/Inkling-2-Mini-Q8_0" -DraftMethod dflash2 -Draft $dflash
    Install-KronkModel "unsloth/Inkling-2-Mini-UD-Q8_K_XL" -DraftMethod dspark -Draft "https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/dspark-Inkling-2-Mini-Q8_0.gguf"
    Install-KronkModel "unsloth/Inkling-2-Mini-UD-Q8_K_XL" -DraftMethod dflash2 -Draft $dflash
    Install-KronkModel "ggml-org/Qwen2.5-Omni-3B-Q4_K_M"
    Install-KronkModel "unsloth/gpt-oss-20b-Q8_0"
    Install-KronkModel "unsloth/Qwen3-1.7B-Q4_K_M"
    Install-KronkModel "nomic-ai/nomic-embed-text-v1.5.Q8_0"
    Install-KronkModel "gpustack/bge-reranker-v2-m3-Q8_0"
    Install-KronkModel "ggml-org/Qwen3-Reranker-0.6B-Q8_0-GGUF/qwen3-reranker-0.6b-q8_0.gguf"
    Install-KronkModel "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0.gguf"
    Install-KronkModel "LiquidAI/d1-Omni-2B-Q8_0"
    Install-KronkModel "LiquidAI/LFM3-1.7B-Q4_K_M"
    Install-SpeakModels -SkipKronkInstall

    Write-Section "INSTALL BUCKY MODELS"
    Install-BuckyModel "ggml-tiny.bin"
    Install-BuckyModel "silero-vad"
}

# ./pwr.ps1 install-speak-models
function Install-SpeakModels {
    param([switch]$SkipKronkInstall)

    if (-not $SkipKronkInstall) {
        Install-Kronk
    }
    Write-Section "INSTALL SPEECH MODELS"
    foreach ($model in Get-Content (Join-Path $RepoRoot ".make/speech-models.txt")) {
        Install-KronkModel $model
    }
}

# ./pwr.ps1 install-test-decision
function Install-TestDecision {
    Install-Kronk
    Write-Section "INSTALL DECISION LIBRARIES AND MODELS"
    Invoke-WithEnvironment -Remove $LocalTestEnvironmentOverrides -Action {
        Invoke-KronkCli -CommandArguments @("libs", "--local")
        foreach ($model in Get-Content (Join-Path $RepoRoot ".make/decision-models.txt")) {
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
    foreach ($model in Get-Content (Join-Path $RepoRoot ".make/malina-models.txt")) {
        Install-MalinaModel $model
    }
}

# Use this to install models for the class.
# ./pwr.ps1 install-class-models
function Install-ClassModels {
    Install-Kronk

    Write-Section "INSTALL MODELS"
    Install-KronkModel "unsloth/Qwen3-0.6B-Q8_0"
    Install-KronkModel "unsloth/Qwen3.5-0.8B-Q8_0"
    Install-KronkModel "mradermacher/Qwopus3.5-4B-Coder.Q8_0"
    Install-KronkModel "ornith-ai/Ornith-1.5-9B-Q4_K_M"
    Install-KronkModel "ggml-org/Qwen2.5-Omni-3B-Q8_0"
    Install-KronkModel "Qwen/Qwen3-Embedding-0.6B-Q8_0.gguf"
    Install-KronkModel "gpustack/bge-reranker-v2-m3-Q8_0"
    Install-BuckyModel "ggml-tiny.bin"
    Install-MalinaModel "sd-1.5"
    Install-KronkModel "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0.gguf"
    Install-KronkModel "LiquidAI/d1-Omni-2B-Q8_0"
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
