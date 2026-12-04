@echo off
setlocal
if not exist dist mkdir dist
echo Ajetaan testit...
go test ./...
if errorlevel 1 exit /b 1
echo Kaannetaan Levysiivooja.exe...
go build -ldflags="-s -w -H windowsgui" -o dist\Levysiivooja.exe .\cmd\spacesweeper
if errorlevel 1 exit /b 1
echo Valmis! Kaynnista: dist\Levysiivooja.exe
endlocal
