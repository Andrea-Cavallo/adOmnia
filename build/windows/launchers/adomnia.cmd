@echo off
rem adOmnia command launcher for cmd and PowerShell (the bin\code.cmd pattern).
rem Forwards every argument to adomnia.exe one level up and returns its exit code.
setlocal
"%~dp0..\adomnia.exe" %*
exit /b %ERRORLEVEL%
