package app.nogame.villager

/**
 * The villager and what's around them, as pixels: a letter a colour
 * ([colours]), a dot for none. From the approved mockups
 * (docs/FINAL_BUILD.md, row 52); each stands on its last row.
 */
class Sprite(vararg rows: String) {
    val w = rows.maxOf { it.length }
    val h = rows.size

    /** Runs of one colour in a row: x, y, length, and the letter. */
    class Run(val x: Int, val y: Int, val len: Int, val c: Char)

    val runs: List<Run> = rows.flatMapIndexed { y, row -> runsOf(row.padEnd(w, '.'), y) }
    val flipped: List<Run> = rows.flatMapIndexed { y, row -> runsOf(row.padEnd(w, '.').reversed(), y) }

    private fun runsOf(row: String, y: Int) = buildList {
        var x = 0
        while (x < row.length) {
            var end = x + 1
            while (end < row.length && row[end] == row[x]) end++
            if (row[x] != '.') add(Run(x, y, end - x, row[x]))
            x = end
        }
    }
}

object Sprites {
    /** The colour (ARGB) of each letter. */
    val colours: Map<Char, Long> = mapOf(
        'B' to 0xFF3F2E23,
        'C' to 0xFF7F97A8,
        'D' to 0xFF7A5A3A,
        'E' to 0xFF2A1C12,
        'F' to 0xFFF0A552,
        'G' to 0xFF6AA94E,
        'H' to 0xFF4F3324,
        'K' to 0xFF3A2A1C,
        'L' to 0xFF7A4E2C,
        'M' to 0xFFE9E1CF,
        'O' to 0xFF9AA0A6,
        'P' to 0xFF5B4A3A,
        'R' to 0xFFB8402F,
        'S' to 0xFFDCA982,
        'T' to 0xFFA8442C,
        'W' to 0xFFF3EAD8,
        'Y' to 0xFFE2B93B,
        'a' to 0xFFC9A26B,
        'b' to 0xFFA8773E,
        'c' to 0xFF5F7788,
        'd' to 0xFF5E4128,
        'f' to 0xFFFFD36B,
        'g' to 0xFF4A8236,
        'k' to 0xFF2A1C12,
        'l' to 0xFF5E3A20,
        'm' to 0xCCC8C8C8,
        'n' to 0xFFCFC6B4,
        'o' to 0xFF6C737A,
        'r' to 0xFFC9452C,
        't' to 0xFF8A3622,
        'v' to 0xFF3F78A0,
        'w' to 0xFF6FB0D8,
        'y' to 0xFFB8902A,
        'z' to 0xFF8C7A5E,
    )

    /** By the fire with a mug. */
    val rest = Sprite(
        "...........z....",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSEESS.m....",
        ".....SSSS..m....",
        "....TTTTT.......",
        "...TTTTTTSM.....",
        "...TtTTTT.M.....",
        "...TTTTTT.......",
        "...PPPPPPPP.....",
        "...PPPPPPPPP....",
        "..LLLLLLL.PP....",
        "..LlaLLlL.BBB...",
    )

    val rest2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSEESS..m...",
        ".....SSSS.m.....",
        "....TTTTT.......",
        "...TTTTTTSM.....",
        "...TtTTTT.M.....",
        "...TTTTTT.......",
        "...PPPPPPPP.....",
        "...PPPPPPPPP....",
        "..LLLLLLL.PP....",
        "..LlaLLlL.BBB...",
    )

    /** By the fire with nothing to do: whittling a stick. */
    val whittle = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "...TTTTTTSDD....",
        "...TtTTTT.......",
        "...TTTTTT.......",
        "...PPPPPPPP.....",
        "...PPPPPPPPP....",
        "..LLLLLLL.PP....",
        "..LlaLLlL.BBB...",
    )

    val whittle2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "...TTTTTTTSDD...",
        "...TtTTTT.......",
        "...TTTTTT.......",
        "...PPPPPPPP.....",
        "...PPPPPPPPP....",
        "..LLLLLLL.PP....",
        "..LlaLLlL.BBB...",
    )

    /** Walking: two steps. */
    val walk = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "...STTTTT.......",
        "....TtTTTS......",
        "....TTTTT.......",
        "....PPPPP.......",
        "....PP..PP......",
        "...PP....PP.....",
        "..BB.....BBB....",
    )

    val walk2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "....TTTTS.......",
        "....TtTTT.......",
        "....TTTTT.......",
        "....PPPPP.......",
        ".....PPP........",
        ".....PPP........",
        ".....BBBB.......",
    )

    /** A session done. */
    val cheer = Sprite(
        "..S.......S.....",
        "..S.RRRRR.S.....",
        "..TRWRRRWRT.....",
        "..TKKKKKKKT.....",
        "...THSSSST......",
        "....HSEESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "....TTTTT.......",
        "....TtTTT.......",
        "....TTTTT.......",
        "....PPPPP.......",
        "...PP...PP......",
        "...PP...PP......",
        "..BB.....BB......",
    )

    /** Woodcutting: the axe down, and up. */
    val chop = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSSDD...",
        "....TTTTT..DOO..",
        "....TtTTT...Oo..",
        "....TTTTT.......",
        "....PPPPP.......",
        "....PP.PP.......",
        "....PP..PP......",
        "...BB...BBB.....",
    )

    val chop2 = Sprite(
        "............OO..",
        "....RRRRR...Oo..",
        "...RWRRRWR..D...",
        "..KKKKKKKKK.D...",
        "....HSSSSS..D...",
        "....HSSESS.SD...",
        ".....SSSS..S....",
        "....TTTTTTTS....",
        "....TTTTT.......",
        "....TtTTT.......",
        "....TTTTT.......",
        "....PPPPP.......",
        "....PP.PP.......",
        "....PP..PP......",
        "...BB...BBB.....",
    )

    val forage = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "....TTTTTS......",
        "....TtTTbDDb....",
        "....TTTTbbbb....",
        "....PPPPbbbb....",
        "....PP..PP......",
        "...PP....PP.....",
        "..BB.....BBB....",
    )

    val forage2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTT.......",
        "....TTTTTSSSS...",
        "....TtTTbDDb....",
        "....TTTTbbbb....",
        "....PPPPbbbb....",
        "....PP..PP......",
        "...PP....PP.....",
        "..BB.....BBB....",
    )

    val fish = Sprite(
        "..............n.",
        "....RRRRR....D..",
        "...RWRRRWR..D...",
        "..KKKKKKKKKD.....",
        "....HSSSSSD......",
        "....HSSESD.......",
        ".....SSSD.......",
        "....TTTSS.......",
        "...TTTTTT.......",
        "...TtTTTT.......",
        "...TTTTTT.......",
        "...PPPPPPPP.....",
        "...PPPPPPPPP....",
        "..........PP....",
        "..........BBB...",
    )

    val water = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSCCC...",
        "....TtTT..CCcC..",
        "....TTTT...cC.w.",
        "....PPPP......w.",
        "....PP.PP.......",
        "....PP.PP.......",
        "....PP.PP.......",
        "....BB.BBB......",
    )

    val water2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSCCC...",
        "....TtTT..CCcC..",
        "....TTTT...cC...",
        "....PPPP.....w..",
        "....PP.PP......w",
        "....PP.PP.......",
        "....PP.PP.......",
        "....BB.BBB......",
    )

    val mine = Sprite(
        "..........OOO...",
        "....RRRRR.O.D...",
        "...RWRRRWR..D...",
        "..KKKKKKKKK.D...",
        "....HSSSSS..D...",
        "....HSSESS.SD...",
        ".....SSSS..S....",
        "....TTTTTTTS....",
        "....TTTTT.......",
        "....TtTTT.......",
        "....TTTTT.......",
        "....PPPPP.......",
        "....PP.PP.......",
        "....PP..PP......",
        "...BB...BBB.....",
    )

    val mine2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSSDDO..",
        "....TTTTT....O..",
        "....TtTTT...OO..",
        "....TTTTT.......",
        "....PPPPP.......",
        "....PP.PP.......",
        "....PP..PP......",
        "...BB...BBB.....",
    )

    val tend = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSoo....",
        "....TtTT..oFo...",
        "....TTTT...m....",
        "....PPPP........",
        "....PP.PP.......",
        "....PP.PP.......",
        "....PP.PP.......",
        "....BB.BBB......",
    )

    val tend2 = Sprite(
        "................",
        "....RRRRR.......",
        "...RWRRRWR......",
        "..KKKKKKKKK.....",
        "....HSSSSS......",
        "....HSSESS......",
        ".....SSSS.......",
        "....TTTTTSoo.m..",
        "....TtTT..oFo...",
        "....TTTT........",
        "....PPPP........",
        "....PP.PP.......",
        "....PP.PP.......",
        "....PP.PP.......",
        "....BB.BBB......",
    )

    val embers = Sprite(
        "......",
        "..r...",
        ".rFr..",
        "lLlLlL",
    )

    val fire = Sprite(
        "..f...",
        ".fF.f.",
        ".FFfF.",
        "FFrFF.",
        "lLlLlL",
    )

    val fireBig = Sprite(
        "...f....",
        "..fF.f..",
        ".fFFfF..",
        ".FFfFFf.",
        "FFFrFFF.",
        "FFrFrFF.",
        "lLlLlLlL",
    )

    val tree = Sprite(
        "....GGG....",
        "..GGGgGGG..",
        ".GGgGGGGGG.",
        "GGGGGGgGGGG",
        "GgGGGGGGGgG",
        "GGGGgGGGGGG",
        ".GGGGGGgGG.",
        "..GGgGGGG..",
        "....lL.....",
        "....lL.....",
        "....lL.....",
        "....lL.....",
        "...llLL....",
    )

    val stump = Sprite(
        ".lLLl.",
        "llLLll",
    )

    /** What piles up as the work goes on. */
    val logs = Sprite(
        "...aL...",
        ".aLaLaL.",
        "aLaLaLaL",
    )

    val logsBig = Sprite(
        "..aLaL..",
        ".aLaLaL.",
        "aLaLaLaL",
        "LaLaLaLa",
    )

    val bush = Sprite(
        ".GrG.",
        "GGGrG",
        "GrGGG",
        ".GGG.",
    )

    val bushPicked = Sprite(
        ".GGG.",
        "GGgGG",
        "GGGgG",
        ".GGG.",
    )

    val shroom = Sprite(
        ".R.",
        "RWR",
        ".M.",
    )

    val pond = Sprite(
        ".wwwwwwwwwwwwwwwwwwwww.",
        "vwwvvvwwvvvvvwwvvvvvvwv",
        "vvvvvvvvvvvvvvvvvvvvvvv",
    )

    val line = Sprite(
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "n",
        "r",
    )

    val fishjump = Sprite(
        ".C.",
        "CCc",
    )

    /** The garden bed early on, and grown. */
    val bedSoil = Sprite(
        "..G.......G......",
        "DDDDDDDDDDDDDDDDD",
        "dDdDdDdDdDdDdDdDd",
    )

    val bed = Sprite(
        ".G...G...G...G...",
        "GgG.GgG.GgG.GgG..",
        "DDDDDDDDDDDDDDDDD",
        "dDdDdDdDdDdDdDdDd",
    )

    val rock = Sprite(
        "....OOOO....",
        "..OOOoOOO...",
        ".OOoOOOYOO..",
        "OOOOOOoOOOO.",
        "OoOOYOOOOoOO",
        "OOOOOOOOOOOO",
    )

    val ore = Sprite(
        ".Y.",
        "YyY",
    )

    val hive = Sprite(
        ".DDDDD.",
        "DDDDDDD",
        "YYYYYYY",
        "yyyyyyy",
        "YYYYYYY",
        "yyykyyy",
        ".D...D.",
    )

    val bees = Sprite(
        "kY...",
        "...kY",
        "Yk...",
        "..Yk.",
    )

    val flowers = Sprite(
        "Y.r.Y",
        "G.G.G",
    )
}
