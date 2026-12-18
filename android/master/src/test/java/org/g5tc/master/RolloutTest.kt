package org.g5tc.master

import org.junit.Assert.*
import org.junit.Test

class RolloutTest {
    @Test fun orderAndSafety(){
        assertEquals(listOf("2","1"),Rollout.order("both"))
        assertEquals(listOf("1"),Rollout.order("1"))
        assertTrue(runCatching{Rollout.order("3")}.isFailure)
        assertFalse(Rollout.complete("0.8.0","0.7.0","0.8.0","success",true))
        assertFalse(Rollout.complete("0.8.0","0.8.0","0.8.0","testing",true))
        assertFalse(Rollout.complete("0.8.0","0.8.0","0.8.0","success",false))
        assertTrue(Rollout.complete("0.8.0","0.8.0","0.8.0","success",true))
        assertFalse(Rollout.aligned("","",true))
        val hash="a".repeat(64)
        assertFalse(Rollout.aligned(hash,hash,false))
        assertFalse(Rollout.aligned(hash,"b".repeat(64),true))
        assertTrue(Rollout.aligned(hash,hash,true))
    }
}
