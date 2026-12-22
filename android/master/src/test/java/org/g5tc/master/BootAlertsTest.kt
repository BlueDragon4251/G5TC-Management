package org.g5tc.master

import org.junit.Assert.*
import org.junit.Test

class BootAlertsTest {
    @Test fun bootSurvivesNewerEvents() {
        val history = listOf("Startdiagnose · OK", "Startdiagnose · unvollständig", "Rotation")
        assertEquals(1, BootAlerts.latest(history))
        assertEquals(-1, BootAlerts.latest(listOf("Tagesbackup", "Keine Startdiagnose · OK")))
        assertEquals(-1, BootAlerts.latest(emptyList()))
        assertTrue(BootAlerts.shouldNotify("new", "old", false))
        assertFalse(BootAlerts.shouldNotify("old", "old", false))
        assertFalse(BootAlerts.shouldNotify("new", null, true))
    }
}
