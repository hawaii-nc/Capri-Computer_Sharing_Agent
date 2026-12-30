@echo off
echo This removes Capri from this computer. Quit Capri from its tray icon first.
echo Your notes and tasks in %USERPROFILE%\.capri are kept.
choice /m "Remove Capri"
if errorlevel 2 exit /b
del "%USERPROFILE%\Desktop\Capri.lnk" 2>nul
del "%APPDATA%\Microsoft\Windows\Start Menu\Programs\Capri.lnk" 2>nul
cd /d "%TEMP%"
start "" /min cmd /c "ping -n 3 127.0.0.1 >nul & rmdir /s /q "%~dp0.""
