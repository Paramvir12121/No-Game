package app.nogame.villager

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** The villager's stage, on the widths phones have (3 dp a pixel: 320 to 480 dp wide). */
class SceneTest {
    private val widths = listOf(95, 108, 119, 126, 149)
    private val min = 60_000L

    private fun villager(items: List<Item>) = items.single { i -> i.sprite.runs.any { it.c == 'R' } && i.sprite.h >= 14 }

    @Test
    fun `everything stays on the stage`() {
        for (cols in widths) for (job in Job.entries) for (stage in Stage.entries) for (cycle in 0..3) for (total in listOf(0L, 25 * min)) {
            for (elapsed in (0L..12_000L step 125) + (0L..25 * min step 7_013)) {
                for (i in Scene.at(cols, Moment(stage, job, false, elapsed, total, cycle), elapsed)) {
                    assertTrue("$job $stage at $elapsed on $cols: x ${i.x}", i.x >= 0 && i.x + i.sprite.w <= cols + 1)
                    assertTrue("$job $stage at $elapsed: too tall", i.sprite.h + i.lift <= Scene.ROWS)
                }
            }
        }
    }

    @Test
    fun `there is always one villager`() {
        for (job in Job.entries) for (stage in Stage.entries) for (rests in listOf(false, true)) for (still in listOf(false, true)) {
            for (e in 0L..20_000L step 125) villager(Scene.at(119, Moment(stage, job, rests, e, 25 * min, 0, still), e))
        }
    }

    @Test
    fun `sits by the fire with no timer`() {
        val items = Scene.at(119, Moment(Stage.Idle, Job.Mining), 0)
        assertEquals(listOf(Sprites.embers, Sprites.whittle), items.map { it.sprite })
        assertTrue(items.all { it.x < 10 })
    }

    @Test
    fun `walks out as focus starts, then works at the right end`() {
        val at = { e: Long -> villager(Scene.at(119, Moment(Stage.Focus, Job.Woodcutting, elapsed = e, total = 25 * min), e)) }
        val xs = (0L..4_500L step 125).map { at(it).x }
        assertEquals(5, xs.first())
        assertEquals("never back or in jumps", true, xs.zipWithNext().all { (a, b) -> b - a in 0..4 })
        assertEquals(96, at(10_000).x)
        assertTrue(at(10_000).sprite in listOf(Sprites.chop, Sprites.chop2))
    }

    @Test
    fun `opened mid-session they are at work`() {
        for (job in Job.entries - Job.Foraging) {
            val v = villager(Scene.at(119, Moment(Stage.Focus, job, elapsed = 10 * min, total = 25 * min), 0))
            assertEquals(job.name, Scene.workX(job, 119), v.x)
            assertTrue(job.name, v.x > 119 / 2)
        }
    }

    @Test
    fun `forages from the fire towards the right, picking each bush`() {
        val seen = (0L until 25 * min step 1_000).map { e ->
            val items = Scene.at(119, Moment(Stage.Focus, Job.Foraging, elapsed = e, total = 25 * min), e)
            villager(items).x to items.count { it.sprite === Sprites.bushPicked }
        }
        assertTrue(seen.zipWithNext().all { (a, b) -> b.first >= a.first && b.second >= a.second })
        assertEquals(4, seen.last().second)
        assertTrue(seen.last().first > 80)
    }

    @Test
    fun `Flow goes round the bushes again`() {
        val m = { e: Long -> Moment(Stage.Focus, Job.Foraging, elapsed = e) }
        val first = villager(Scene.at(119, m(1 * min), 0)).x
        assertEquals(first, villager(Scene.at(119, m(26 * min), 0)).x)
        assertTrue("walks back to the first", villager(Scene.at(119, m(25 * min + 500), 0)).flip)
    }

    @Test
    fun `a break brings them back to a mug, the work waiting faded`() {
        val m = { e: Long -> Moment(Stage.Break, Job.Mining, elapsed = e, total = 5 * min, cycle = 1) }
        assertTrue(villager(Scene.at(119, m(500), 500)).flip)
        val items = Scene.at(119, m(2 * min), 0)
        assertSame(Sprites.rest, villager(items).sprite)
        assertEquals(5, villager(items).x)
        assertEquals(0.5f, items.single { it.sprite === Sprites.rock }.alpha)
    }

    @Test
    fun `cheers when a session is done, then sits`() {
        val v = { e: Long -> villager(Scene.at(119, Moment(Stage.Done, Job.Fishing, elapsed = e, cycle = 2), e)) }
        val home = Scene.walkMs(Scene.workX(Job.Fishing, 119), 5)
        assertSame(Sprites.cheer, v(home + 100).sprite)
        assertTrue(v(home + 10_000).sprite in listOf(Sprites.rest, Sprites.rest2))
        assertSame("long done, unseen", Sprites.rest, v(Long.MAX_VALUE / 2 / 2000 * 2000).sprite)
    }

    @Test
    fun `an activity resting for the season keeps them by the fire`() {
        val items = Scene.at(119, Moment(Stage.Focus, Job.Gardening, rests = true, elapsed = 10 * min, total = 25 * min), 0)
        assertEquals(5, villager(items).x)
        assertEquals("no garden bed", 2, items.size)
    }

    @Test
    fun `still, nothing changes with the clock`() {
        for (job in Job.entries) for (stage in Stage.entries) {
            val m = Moment(stage, job, elapsed = 1_000, total = 25 * min, cycle = 1, still = true)
            val looks = (0L..60_000L step 125).map { c -> Scene.at(119, m, c).map { listOf(it.sprite, it.x, it.flip, it.lift) } }
            assertEquals("$job $stage", 1, looks.distinct().size)
            assertFalse(Scene.lively(119, m))
        }
    }

    @Test
    fun `the fire and the wood pile grow`() {
        val at = { e: Long, c: Int -> Scene.at(119, Moment(Stage.Focus, Job.Woodcutting, elapsed = e, total = 25 * min, cycle = c), 0).map { it.sprite } }
        assertTrue(Sprites.fire in at(min, 0) && Sprites.logs !in at(min, 0))
        assertTrue(Sprites.fireBig in at(20 * min, 0) && Sprites.logs in at(20 * min, 0))
        assertTrue(Sprites.logsBig in at(min, 2))
    }

    @Test
    fun `an activity not known is woodcutting`() {
        assertEquals(Job.Woodcutting, Job.of(""))
        assertEquals(Job.Woodcutting, Job.of("juggling"))
        assertEquals(Job.Beekeeping, Job.of("beekeeping"))
    }

    @Test
    fun `every pixel has a colour`() {
        val sprites = Sprites::class.java.declaredFields.filter { it.type == Sprite::class.java }.map { it.isAccessible = true; it.get(Sprites) as Sprite }
        assertTrue(sprites.size > 30)
        for (s in sprites) for (r in s.runs) assertTrue("${r.c}", r.c in Sprites.colours)
    }
}
