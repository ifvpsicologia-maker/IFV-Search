@echo off
rem Sobe o IFV Search (janela minimizada) e abre no navegador.
rem Pra desligar, feche a janela "IFV Search" na barra de tarefas.
cd /d "%~dp0"
set DISABLE_TELEMETRY=1
start "IFV Search" /min ifv-search.exe -web -addr :8080 -c 4 -data-folder webdata
timeout /t 3 /nobreak >nul
start "" http://localhost:8080
