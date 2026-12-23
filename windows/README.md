# G5TC Agent 1.0.0 für Windows 10 und 11

Das Setup benötigt .NET Framework 4.8 und installiert für das aktuelle Konto. Der Windows-Installer ist nicht signiert. Bei Updates den laufenden Agenten über das Symbol neben der Uhr beenden.

1. Master 1.1.0 installieren und beide Home Manager auf 0.9.1 aktualisieren. Beide Router müssen mit Master gekoppelt sein.
2. In Master unter Netzwerkzentrale → PCs das Routerprofil kopieren oder sicher an den eigenen Laptop teilen. Es enthält die beiden Zertifikat-Fingerabdrücke und ggf. die Tailscale-Adressen der Router. Es enthält keine Admin-Schlüssel.
3. Setup starten, Profil einfügen, gewünschte Optionen auswählen, speichern und beide Fingerabdrücke mit dem Handy vergleichen. Nur dem Profil aus der eigenen App vertrauen.
4. Unter PCs den QR-Code am Laptop scannen und die angezeigte ID auf beiden Geräten vergleichen. Kopplung für beide Häuser bestätigen. Falls ein Haus fehlt, nach Wiederherstellung der Verbindung den gleichen Code noch einmal scannen.

Der Agent läuft in der angemeldeten Sitzung und fragt alle acht Sekunden per HTTPS an. Er öffnet keinen eingehenden Port. Ein fester Schlüssel je Haus und eine gemeinsame ID bleiben beim Wechsel von WLAN zu LAN erhalten. Der Router prüft die DHCP-Zuordnung. Bei geändertem Routerzertifikat muss das Profil neu übertragen werden. Die Gerätekarte unterscheidet weiterhin Netzwerkkarten anhand ihrer MAC.

Optional Tailscale auf dem PC verbinden, vor dem Scannen die Option aktivieren und speichern. Die Router brauchen den konfigurierten Master-Fernzugriff. Die Tailscale-Regeln müssen dem Laptop den Zugriff auf TCP 9445 der Router erlauben. Die PC-Freigabe gibt keine Admin-Rechte. Nur ohne passendes Heimnetz wird Haus 1 und bei Bedarf Haus 2 über Tailscale versucht. Bei geänderter Tailscale-IP oder Widerruf das Profil speichern und erneut scannen. Zur vollständigen Entkopplung in Master den Laptop aus beiden Häusern entfernen. Das Profil bleibt bei einer Deinstallation unter %LOCALAPPDATA%\G5TC\Roaming erhalten. Nach dem Entkoppeln kann der Ordner gelöscht werden.

Autostart bei Anmeldung, Sperren und Herunterfahren sind einzeln aktivierbar. Herunterfahren erfordert jedes Mal eine lokale Bestätigung innerhalb von 15 Sekunden. Schließen minimiert in den Infobereich, dort sind Pause und Beenden verfügbar. Die bisherige PowerShell-Version ist für die neue Kopplung nicht erforderlich und sollte nicht parallel laufen.

## Bisheriger LAN-Agent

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
