package org.g5tc.master

import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

internal object BackupReports {
    fun supported(version:String):Boolean {
        val parts=version.split('.').map { it.toIntOrNull() ?: return false }
        if(parts.size!=3 || parts.any{it<0})return false
        return parts[0]>0 || parts[1]>8 || parts[1]==8 && parts[2]>=3
    }

    fun retryLabel(version:String)=if(supported(version))
        "Backup erneut versuchen · bei geänderter Quelle bis zu 3 Wiederholungen täglich, sonst eine"
    else "Backup einmal täglich erneut versuchen"

    fun line(at:String,state:String,detail:String,zone:ZoneId=ZoneId.systemDefault()):String {
        val stamp=runCatching {
            DateTimeFormatter.ofPattern("dd.MM.yyyy HH:mm:ss").withZone(zone).format(Instant.parse(at))
        }.getOrDefault("Zeit unbekannt")
        val label=when(state){"ok"->"Erfolg";"failed"->"Fehler";else->"Unklar"}
        return "$stamp · $label\n$detail"
    }
}
