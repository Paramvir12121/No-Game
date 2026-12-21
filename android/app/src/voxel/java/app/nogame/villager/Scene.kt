package app.nogame.villager

import kotlin.math.abs

/**
 * What the villager's stage shows (docs/FINAL_BUILD.md, row 52): the
 * timer card's top edge, the fire at its left end. With no timer, and on
 * breaks, the villager sits by the fire; while focusing they work at the
 * right end of the edge, or, foraging, across it. Worked out from the
 * timer alone, so the same moment always looks the same: opening the app
 * mid-session finds them at work, not setting out.
 */

/** What the villager does while focusing, by Voxel Study's names. */
enum class Job(val id: String) {
    Woodcutting("woodcutting"),
    Foraging("foraging"),
    Fishing("fishing"),
    Gardening("gardening"),
    Beekeeping("beekeeping"),
    Mining("mining"),
    ;

    companion object {
        /** The job named, woodcutting if it isn't known (no computer paired yet). */
        fun of(id: String) = entries.firstOrNull { it.id == id } ?: Woodcutting
    }
}

enum class Stage { Idle, Focus, Break, Done }

/** The timer, as the stage needs it. */
class Moment(
    val stage: Stage,
    val job: Job,
    /** The job can't be done this season: they stay by the fire. */
    val rests: Boolean = false,
    /** How long the stage has gone on (ms), pauses left out. */
    val elapsed: Long = 0,
    /** The focus's whole length (ms); 0 when it counts up (Flow). */
    val total: Long = 0,
    /** Focus phases done since the last long break. */
    val cycle: Int = 0,
    /** Nothing moves: turned off, or paused. */
    val still: Boolean = false,
)

/** A sprite on the stage: its left edge from the left, and how far over the ground. */
class Item(val sprite: Sprite, val x: Int, val flip: Boolean = false, val lift: Int = 0, val alpha: Float = 1f)

object Scene {
    /** The stage's height in pixels, the tallest sprite and a jump. */
    const val ROWS = 17

    /** Where the fire's light centres. */
    const val FIRE_X = 5

    /** Where they sit by the fire. */
    private const val SEAT = 5

    /** Pixels walked in a second. */
    private const val PACE = 16

    /** A cheer's length (ms), when a session is done. */
    private const val CHEER = 2_500L

    /** Flow has no length: a bush, or the fire's growing, by this much focus (ms). */
    private const val FLOW_BUSH = 5 * 60_000L
    private const val FLOW_FULL = 25 * 60_000L
    private const val BUSHES = 5

    /** How long the way between two places takes (ms). */
    fun walkMs(from: Int, to: Int): Long = abs(to - from) * 1000L / PACE

    /** Where they stand to do the job, on a stage cols wide (foraging: at the first bush). */
    fun workX(job: Job, cols: Int): Int = when (job) {
        Job.Woodcutting -> cols - 23
        Job.Foraging -> bushX(0, cols) - 11
        Job.Fishing -> cols - 36
        Job.Gardening -> cols - 30
        Job.Beekeeping -> cols - 25
        Job.Mining -> cols - 27
    }

    private fun bushX(i: Int, cols: Int) = 26 + i * (cols - 26 - 13) / (BUSHES - 1)

    /** Whether someone is on their way, or cheering, at m: the stage is then drawn more often. */
    fun lively(cols: Int, m: Moment): Boolean {
        if (m.still) return false
        val far = walkMs(SEAT, workX(m.job, cols))
        return when (m.stage) {
            Stage.Idle -> false
            Stage.Focus -> !m.rests && (m.elapsed < far || (m.job == Job.Foraging && forager(cols, m).walking))
            Stage.Break, Stage.Done -> m.elapsed < (if (m.rests) 0 else walkBackMs(cols, m)) + CHEER
        }
    }

    /** The stage at m; clock (ms, any start) drives what goes round and round. */
    fun at(cols: Int, m: Moment, clock: Long): List<Item> = buildList {
        val beat = if (m.still) 0 else (clock / 500 % 2).toInt()
        // The fire: embers with no timer, growing through the session, at its biggest when it's done.
        val lit = if (m.total > 0) m.elapsed.toFloat() / m.total else m.elapsed.toFloat() / FLOW_FULL
        val fire = when (m.stage) {
            Stage.Idle -> Sprites.embers
            Stage.Focus -> if (lit >= 0.6f) Sprites.fireBig else Sprites.fire
            Stage.Break -> Sprites.fire
            Stage.Done -> Sprites.fireBig
        }
        val flicker = if (m.still) 0 else (clock / 250 % 2).toInt()
        add(Item(fire, if (fire === Sprites.fireBig) 1 else 2, flip = flicker == 1))

        if (m.stage == Stage.Idle) {
            add(Item(if (beat == 0) Sprites.whittle else Sprites.whittle2, SEAT, flip = true))
            return@buildList
        }
        if (!m.rests) props(cols, m, clock)
        when (m.stage) {
            Stage.Focus -> focusing(cols, m, clock, beat)
            else -> resting(cols, m, clock)
        }
    }

    /** The job's surroundings; on breaks they stay, faded, for the next session. */
    private fun MutableList<Item>.props(cols: Int, m: Moment, clock: Long) {
        val alpha = if (m.stage == Stage.Break) 0.5f else 1f
        fun put(s: Sprite, x: Int, lift: Int = 0) = add(Item(s, x, lift = lift, alpha = alpha))
        // How far on the work is: the phases done, and this one's part.
        val part = if (m.stage == Stage.Focus) (m.elapsed.toFloat() / (if (m.total > 0) m.total else FLOW_FULL)).coerceIn(0f, 1f) else 0f
        val grown = m.cycle + part
        val drift = if (m.still) 0 else (clock / 700 % 3).toInt()
        when (m.job) {
            Job.Woodcutting -> {
                put(if (m.stage == Stage.Done) Sprites.stump else Sprites.tree, if (m.stage == Stage.Done) cols - 10 else cols - 13)
                if (grown >= 2f) put(Sprites.logsBig, cols - 45) else if (grown >= 0.25f) put(Sprites.logs, cols - 43)
            }
            Job.Foraging -> {
                val picked = when (m.stage) {
                    Stage.Focus -> forager(cols, m).bush
                    else -> BUSHES
                }
                for (i in 0 until BUSHES) put(if (i < picked) Sprites.bushPicked else Sprites.bush, bushX(i, cols))
                put(Sprites.shroom, cols - 5)
            }
            Job.Fishing -> {
                put(Sprites.pond, cols - 24)
                // Now and then a fish jumps.
                if (!m.still && m.stage == Stage.Focus && clock / 250 % 36 < 3) put(Sprites.fishjump, cols - 11, lift = 3 + (clock / 250 % 36 % 2).toInt())
            }
            Job.Gardening -> put(if (grown >= 0.5f) Sprites.bed else Sprites.bedSoil, cols - 19)
            Job.Beekeeping -> {
                put(Sprites.flowers, cols - 53)
                put(Sprites.flowers, cols - 39)
                put(Sprites.hive, cols - 11)
                put(Sprites.bees, cols - 7 + (drift - 1), lift = 9 + drift % 2)
            }
            Job.Mining -> {
                put(Sprites.rock, cols - 14)
                if (grown >= 0.25f) put(Sprites.ore, cols - 33)
                if (grown >= 1.5f) put(Sprites.ore, cols - 38)
            }
        }
    }

    /** The bush the forager is at (from 0), where they are, and whether they're between two. */
    private class Forager(val bush: Int, val x: Int, val walking: Boolean, val back: Boolean)

    private fun forager(cols: Int, m: Moment): Forager {
        val each = if (m.total > 0) (m.total / BUSHES).coerceAtLeast(1) else FLOW_BUSH
        val n = m.elapsed / each
        // A set length has its five bushes; Flow goes round again, the berries grown back.
        val i = if (m.total > 0) n.coerceAtMost(BUSHES - 1L).toInt() else (n % BUSHES).toInt()
        val from = if (n == 0L) SEAT else bushX(if (i == 0) BUSHES - 1 else i - 1, cols) - 11
        val to = bushX(i, cols) - 11
        val gone = m.elapsed - n * each
        val way = walkMs(from, to).coerceAtMost(each)
        if (m.still || gone >= way) return Forager(i, to, false, false)
        return Forager(i, from + ((to - from) * gone / way).toInt(), true, to < from)
    }

    private fun MutableList<Item>.focusing(cols: Int, m: Moment, clock: Long, beat: Int) {
        if (m.rests) {
            add(Item(if (beat == 0) Sprites.whittle else Sprites.whittle2, SEAT, flip = true))
            return
        }
        if (m.job == Job.Foraging) {
            val f = forager(cols, m)
            if (f.walking) walker(f.x, f.back, clock)
            else add(Item(if (m.still || clock / 700 % 3 != 1L) Sprites.forage else Sprites.forage2, f.x))
            return
        }
        val to = workX(m.job, cols)
        val way = walkMs(SEAT, to)
        if (!m.still && m.elapsed < way) {
            walker(SEAT + ((to - SEAT) * m.elapsed / way).toInt(), false, clock)
            return
        }
        // At work: a stroke, then a longer moment before the next.
        val stroke = !m.still && clock / 400 % 3 == 1L
        when (m.job) {
            Job.Woodcutting -> add(Item(if (stroke) Sprites.chop2 else Sprites.chop, to))
            Job.Mining -> add(Item(if (stroke) Sprites.mine2 else Sprites.mine, to))
            Job.Gardening -> add(Item(if (beat == 1) Sprites.water2 else Sprites.water, to))
            Job.Beekeeping -> add(Item(if (stroke) Sprites.tend2 else Sprites.tend, to))
            else -> {
                add(Item(Sprites.fish, to))
                add(Item(Sprites.line, to + 14, lift = 2))
            }
        }
    }

    /** How long the way back to the fire takes: from where the work ended. */
    private fun walkBackMs(cols: Int, m: Moment) = walkMs(leftFrom(m, cols), SEAT)

    private fun leftFrom(m: Moment, cols: Int) = if (m.job == Job.Foraging) bushX(BUSHES - 1, cols) - 11 else workX(m.job, cols)

    /** A break, or a session done: back to the fire, a cheer, then a seat and a mug. */
    private fun MutableList<Item>.resting(cols: Int, m: Moment, clock: Long) {
        if (!m.still) {
            val from = leftFrom(m, cols)
            val way = if (m.rests) 0 else walkBackMs(cols, m)
            if (m.elapsed < way) {
                walker(from + ((SEAT - from) * m.elapsed / way).toInt(), true, clock)
                return
            }
            if (m.elapsed < way + CHEER) {
                add(Item(Sprites.cheer, 12, lift = (clock / 250 % 2).toInt()))
                return
            }
        }
        add(Item(if (m.still || clock / 1000 % 2 == 0L) Sprites.rest else Sprites.rest2, SEAT, flip = true))
    }

    private fun MutableList<Item>.walker(x: Int, back: Boolean, clock: Long) {
        add(Item(if (clock / 250 % 2 == 0L) Sprites.walk else Sprites.walk2, x, flip = back))
    }
}
