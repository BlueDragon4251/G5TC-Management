# G5TC PC-Agent für Windows

1. Master 1.0.0 und Home Manager 0.9.0 verwenden. Den Windows-PC per DHCP im LAN des jeweiligen Routers verbinden.
2. Unter Netzwerkzentrale → Karte das richtige Haus und den PC auswählen. Unter „Windows koppeln“ den Fingerabdruck des direkt gekoppelten Routers ablesen. Nur die eigene vertrauenswürdige Master-App als Quelle verwenden.
3. Im heruntergeladenen Verzeichnis in PowerShell 7.2 oder neuer als normaler Benutzer starten. Für Haus 1 die 2 durch 1 ersetzen.

```powershell
pwsh -NoProfile -File .\G5TC-Agent.ps1 -House 2
```

Den Fingerabdruck eingeben. Der Agent zeigt einen öffentlichen 64-stelligen Kopplungscode. Diesen in Master eintragen. Das lokale Geheimnis bleibt im Windows-Profil unter %LOCALAPPDATA%\G5TC und wird mit dem Benutzerkonto geschützt. Keine XML-Datei weitergeben. Bei geänderter Netzwerkkarte oder zufälliger MAC-Adresse den alten PC entkoppeln und die neue MAC prüfen.

Standardmäßig meldet der Agent nur Computername, Betriebssystemversion, freien Arbeitsspeicher und freien Speicher auf C. Um das Sperren zuzulassen, den Agenten mit -AllowLock starten. Für die Anforderung zum Herunterfahren zusätzlich -AllowShutdown verwenden. Herunterfahren erfordert jedes Mal eine lokale Bestätigung innerhalb von 15 Sekunden. Ohne Bestätigung läuft der PC weiter. Ein erfolgreicher Abruf bestätigt noch keine Ausführung.

Der Agent braucht eine interaktive Sitzung und fragt alle acht Sekunden den Router im LAN ab. Auf dem PC wird kein Port geöffnet. Der Agent endet mit Strg+C. In Master kann die Kopplung jederzeit entfernt werden. Wake-on-LAN zum Einschalten arbeitet unabhängig davon und erfordert Unterstützung durch PC und Netzwerkadapter.
