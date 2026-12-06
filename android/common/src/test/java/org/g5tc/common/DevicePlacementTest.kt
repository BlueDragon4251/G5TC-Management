package org.g5tc.common
import org.junit.Assert.*
import org.junit.Test
class DevicePlacementTest {
    @Test fun movedToHouse1(){
        assertEquals("1",DevicePlacement.choose(listOf(Observation("2",100,true),Observation("1",110,true))))
    }
    @Test fun liveBeatsOldObservation(){
        assertEquals("2",DevicePlacement.choose(listOf(Observation("1",110,false),Observation("2",100,true))))
    }
    @Test fun unknownAndTie(){
        assertNull(DevicePlacement.choose(listOf(Observation("1",0,false),Observation("2",0,false))))
        assertNull(DevicePlacement.choose(listOf(Observation("1",100,true),Observation("2",100,true))))
    }
}
