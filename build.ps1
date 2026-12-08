$ErrorActionPreference = 'Stop'
$previousOS = $env:GOOS
$previousArch = $env:GOARCH
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    go build -o tui.exe .\cmd\tui
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
finally {
    $env:GOOS = $previousOS
    $env:GOARCH = $previousArch
}
