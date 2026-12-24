import groovy.json.JsonSlurper

// Kotlin Multiplatform: the Android app uses the JVM build. The JavaScript one is for the web app.
plugins {
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.kotlin.serialization)
}

/**
 * Writes `Strings.kt` from the shared copy (core/strings/en.json): an object per
 * group, a `const val` per text, and a function for a text with `{placeholders}`, which become its parameters.
 */
abstract class GenerateStrings : DefaultTask() {
    @get:InputFile
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val source: RegularFileProperty

    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @TaskAction
    fun generate() {
        @Suppress("UNCHECKED_CAST")
        val root = JsonSlurper().parse(source.get().asFile) as Map<String, Any?>
        val out = StringBuilder()
        out.append("// Generated from core/strings/en.json by :core:model:generateStrings. Edit that file, not this one.\n\n")
        out.append("package nl.sielcken.seer.core.model\n\n")
        out.append("/** The copy the app shows, from core/strings/en.json. */\n")
        out.append("@Suppress(\"ConstPropertyName\", \"FunctionName\")\n")
        writeGroup(out, "Strings", root, 0)
        val dir = output.get().asFile.resolve("nl/sielcken/seer/core/model")
        dir.mkdirs()
        dir.resolve("Strings.kt").writeText(out.toString())
    }

    private fun writeGroup(out: StringBuilder, name: String, group: Map<String, Any?>, depth: Int) {
        val pad = "    ".repeat(depth)
        out.append("${pad}object $name {\n")
        group.forEach { (key, value) ->
            require(KEY.matches(key)) { "String key \"$key\" in en.json should be camelCase letters and digits" }
            when (value) {
                is Map<*, *> -> {
                    @Suppress("UNCHECKED_CAST")
                    writeGroup(out, key.replaceFirstChar { it.uppercase() }, value as Map<String, Any?>, depth + 1)
                }
                is String -> writeText(out, key, value, "$pad    ")
                else -> error("\"$key\" in en.json should be a text or a group, not $value")
            }
        }
        out.append("$pad}\n")
    }

    private fun writeText(out: StringBuilder, key: String, text: String, pad: String) {
        val params = PLACEHOLDER.findAll(text).map { it.groupValues[1] }.distinct().toList()
        val escaped = text.replace("\\", "\\\\").replace("\"", "\\\"").replace("\n", "\\n").replace("$", "\\$")
        if (params.isEmpty()) {
            out.append("${pad}const val $key = \"$escaped\"\n")
        } else {
            val body = PLACEHOLDER.replace(escaped) { "\${${it.groupValues[1]}}" }
            out.append("${pad}fun $key(${params.joinToString { "$it: Any" }}): String = \"$body\"\n")
        }
    }

    private companion object {
        val KEY = Regex("[a-z][A-Za-z0-9]*")
        val PLACEHOLDER = Regex("\\{([a-z][A-Za-z0-9]*)}")
    }
}

val generateStrings = tasks.register<GenerateStrings>("generateStrings") {
    source.set(rootProject.layout.projectDirectory.file("core/strings/en.json"))
    output.set(layout.buildDirectory.dir("generated/strings"))
}

kotlin {
    jvmToolchain(21)
    jvm()
    js { nodejs() }

    sourceSets {
        commonMain {
            kotlin.srcDir(generateStrings.flatMap { it.output })
        }
        commonMain.dependencies {
            api(libs.kotlinx.serialization.json)
            api(libs.kotlinx.datetime)
        }
        jvmTest.dependencies {
            implementation(libs.junit)
        }
    }
}

// `test` runs the JVM tests too, as in the other shared modules (CI runs `test`, with `--tests` at times).
val jvmTest = tasks.named<Test>("jvmTest")
// It takes jvmTest's classes and classpath, not jvmTest itself: those carry only the compile tasks, while a mapped
// jvmTest provider made `test` depend on jvmTest, so every test ran twice (and `--tests` filtered only the second run).
tasks.register<Test>("test") {
    val jvm = jvmTest.get()
    testClassesDirs = jvm.testClassesDirs
    classpath = jvm.classpath
}
