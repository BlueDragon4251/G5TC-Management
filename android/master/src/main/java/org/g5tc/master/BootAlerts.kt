package org.g5tc.master

// Events arrive in insertion order. A corrected wall clock can move backwards.
internal object BootAlerts {
    fun latest(messages: List<String>): Int =
        messages.indexOfLast { it.startsWith("Startdiagnose · ") }
    fun shouldNotify(key: String, previous: String?, resolved: Boolean): Boolean =
        !resolved && key != previous
}
