package nl.sielcken.seer.core.model

private val w = Strings.Play

// What subtitles can look like. The web app and seer's own player on the TV have the same in web/src/subtitle-look.js
// (SyncTest compares them), and the server knows the names (Look in internal/play).

/** One of the things to choose. [key] is its name for the server. */
interface SubtitleChoice { val key: String; val label: String }

/** Some fonts are small or wide for their size, which [scale] makes up for. */
enum class SubtitleFont(override val key: String, override val label: String, val scale: Float) : SubtitleChoice {
    STANDARD("standard", w.fontStandard, 1f),
    NARROW("narrow", w.fontNarrow, 1.15f),
    ROUNDED("rounded", w.fontRounded, 1.05f),
    SERIF("serif", w.fontSerif, 1.05f),
    TYPEWRITER("typewriter", w.fontTypewriter, .9f),
}

enum class SubtitleInk(override val key: String, override val label: String, val colour: Long) : SubtitleChoice {
    WHITE("white", w.white, 0xFFFFFFFF),
    GREY("grey", w.grey, 0xFFBFBFBF),
    YELLOW("yellow", w.yellow, 0xFFFFE24A),
    GREEN("green", w.green, 0xFF7DF08A),
    CYAN("cyan", w.cyan, 0xFF6FE8FF),
}

/** [width] is how far the black edge comes out of the letters, in parts of their size. */
enum class SubtitleOutline(override val key: String, override val label: String, val width: Float) : SubtitleChoice {
    NONE("none", w.none, 0f),
    THIN("thin", w.thin, .035f),
    NORMAL("normal", w.normal, .07f),
    THICK("thick", w.thick, .11f),
}

/** How far it falls to the right and down, how much it fades and how dark it is. */
enum class SubtitleShadow(override val key: String, override val label: String, val x: Float, val y: Float, val blur: Float, val dark: Float) : SubtitleChoice {
    NONE("none", w.none, 0f, 0f, 0f, 0f),
    SOFT("soft", w.soft, 0f, .05f, .2f, .8f),
    STRONG("strong", w.strong, .12f, .12f, .08f, .9f),
}

enum class SubtitleBackground(override val key: String, override val label: String, val dark: Float) : SubtitleChoice {
    NONE("none", w.none, 0f),
    HALF("half", w.half, .6f),
    BLACK("black", w.black, 1f),
}

private fun <T : SubtitleChoice> List<T>.of(key: String, usual: T) = find { it.key == key } ?: usual

val SubtitleLook.letters get() = SubtitleFont.entries.of(font, SubtitleFont.STANDARD)
val SubtitleLook.ink get() = SubtitleInk.entries.of(colour, SubtitleInk.WHITE)
val SubtitleLook.edge get() = SubtitleOutline.entries.of(outline, SubtitleOutline.NORMAL)
val SubtitleLook.falls get() = SubtitleShadow.entries.of(shadow, SubtitleShadow.SOFT)
val SubtitleLook.behind get() = SubtitleBackground.entries.of(background, SubtitleBackground.NONE)

/** What can be chosen, in the order both apps list it. */
enum class SubtitleOption(val label: String, val choices: List<SubtitleChoice>, val of: (SubtitleLook) -> SubtitleChoice, private val with: (SubtitleLook, String) -> SubtitleLook) {
    FONT(w.font, SubtitleFont.entries, { it.letters }, { l, key -> l.copy(font = key) }),
    COLOUR(w.colour, SubtitleInk.entries, { it.ink }, { l, key -> l.copy(colour = key) }),
    OUTLINE(w.outline, SubtitleOutline.entries, { it.edge }, { l, key -> l.copy(outline = key) }),
    SHADOW(w.shadow, SubtitleShadow.entries, { it.falls }, { l, key -> l.copy(shadow = key) }),
    BACKGROUND(w.background, SubtitleBackground.entries, { it.behind }, { l, key -> l.copy(background = key) }),
    ;

    /** The next or the previous choice, and the first again after the last. */
    fun step(look: SubtitleLook, by: Int) = with(look, choices[(choices.indexOf(of(look)) + by).mod(choices.size)].key)
}
