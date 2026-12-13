#!/usr/bin/env bash
# Instala o IFV Search no Mac ou Linux (compila a partir do código).
set -euo pipefail
cd "$(dirname "$0")"

achar_go() {
    if command -v go >/dev/null 2>&1; then return 0; fi
    if [ -x "$HOME/.mazyos-go/go/bin/go" ]; then
        export PATH="$HOME/.mazyos-go/go/bin:$PATH"
        return 0
    fi
    local versao arq so
    versao=$(sed -n 's/^go //p' go.mod | head -1)
    so=$(uname -s | tr '[:upper:]' '[:lower:]')
    case "$(uname -m)" in
        x86_64|amd64) arq=amd64 ;;
        arm64|aarch64) arq=arm64 ;;
        *) echo "Arquitetura não suportada"; exit 1 ;;
    esac
    echo "Instalando Go $versao (só pra compilar, em ~/.mazyos-go)..."
    mkdir -p "$HOME/.mazyos-go"
    curl -fsSL "https://go.dev/dl/go${versao}.${so}-${arq}.tar.gz" | tar -xz -C "$HOME/.mazyos-go"
    export PATH="$HOME/.mazyos-go/go/bin:$PATH"
}

achar_go
go build -ldflags "-s -w" -o ifv-search .
rm -f mazyos-scraper
echo "IFV Search instalado. Pra abrir: bash abrir.sh"
