package org.g5tc.master

import java.time.ZoneId
import org.junit.Assert.*
import org.junit.Test

class BackupReportsTest {
    @Test fun rollingUpgrade(){
        for(v in listOf("0.8.2","0.7.1","","0.8","0.8.3-test")){
            assertFalse(BackupReports.supported(v))
            assertTrue(BackupReports.retryLabel(v).contains("einmal"))
        }
        for(v in listOf("0.8.3","0.8.10","0.10.0","1.0.0")){
            assertTrue(BackupReports.supported(v))
            assertTrue(BackupReports.retryLabel(v).contains("3 Wiederholungen"))
        }
    }
    @Test fun renderTimeAndDetail(){
        val text=BackupReports.line("2026-12-23T04:30:00.123Z","failed","Quelle geändert",ZoneId.of("Europe/Vienna"))
        assertEquals("23.12.2026 05:30:00 · Fehler\nQuelle geändert",text)
        assertTrue(BackupReports.line("bad","ok","Archiv").startsWith("Zeit unbekannt"))
    }
}
