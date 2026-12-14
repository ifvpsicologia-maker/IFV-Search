# Instala o IFV Search no Windows (compila a partir deste repositório) e abre no navegador.
# Uso: powershell -ExecutionPolicy Bypass -File instalar.ps1 [-NaoAbrir]
param([switch]$NaoAbrir)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
Set-Location $PSScriptRoot

$exe = Join-Path $PSScriptRoot 'ifv-search.exe'

function Achar-Go {
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }

    $local = Join-Path $env:LOCALAPPDATA 'Programs\go\bin\go.exe'
    if (Test-Path $local) { return $local }

    $versao = (Select-String -Path go.mod -Pattern '^go (\S+)').Matches[0].Groups[1].Value
    $arq = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
    Write-Host "Instalando Go $versao (só pra compilar, na pasta do usuário)..."
    $zip = Join-Path $env:TEMP "go$versao.zip"
    Invoke-WebRequest "https://go.dev/dl/go$versao.windows-$arq.zip" -OutFile $zip
    $destino = Join-Path $env:LOCALAPPDATA 'Programs'
    New-Item -ItemType Directory -Force $destino | Out-Null
    Expand-Archive $zip -DestinationPath $destino -Force
    Remove-Item $zip -Force
    return $local
}

Write-Host 'Compilando IFV Search a partir deste código (marca IFV)...'
$go = Achar-Go
& $go build -ldflags '-s -w' -o $exe .
if ($LASTEXITCODE -ne 0) { throw 'A compilação falhou.' }

# Remove o executável antigo do MazyOS, se existir nesta pasta
$antigo = Join-Path $PSScriptRoot 'mazyos-scraper.exe'
if (Test-Path $antigo) {
    Remove-Item $antigo -Force
}

Write-Host ''
Write-Host 'IFV Search instalado.'
Write-Host 'Pra abrir depois: dois cliques em "Abrir IFV Search.cmd".'

if (-not $NaoAbrir) {
    Start-Process -FilePath (Join-Path $PSScriptRoot 'Abrir IFV Search.cmd') -WorkingDirectory $PSScriptRoot
    Write-Host 'Abrindo em http://localhost:8080 (a primeira busca baixa um navegador, uns 150 MB).'
}
