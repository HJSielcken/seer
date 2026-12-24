// The client of seer's API. Kotlin Multiplatform, as :core:model: the Android app uses the JVM build.
plugins {
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvmToolchain(21)
    jvm()
    js { nodejs() }

    sourceSets {
        commonMain.dependencies {
            api(project(":core:model"))
            api(libs.kotlinx.coroutines.core)
        }
        jvmMain.dependencies {
            api(libs.okhttp)
        }
        jvmTest.dependencies {
            implementation(libs.junit)
            implementation(libs.kotlinx.coroutines.test)
            implementation(libs.okhttp.mockwebserver)
        }
    }
}

// `test` runs the JVM tests, as in :core:model.
val jvmTest = tasks.named<Test>("jvmTest")
tasks.register<Test>("test") {
    val jvm = jvmTest.get()
    testClassesDirs = jvm.testClassesDirs
    classpath = jvm.classpath
}
