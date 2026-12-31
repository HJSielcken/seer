plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    // What the app and seer say to each other while the phone casts (Casting.kt).
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.roborazzi)
    alias(libs.plugins.sentry)
}

android {
    namespace = "nl.sielcken.seer"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "nl.sielcken.seer"
        minSdk = 26
        targetSdk = 36
        // The real version code is set per APK below, not here, so a new run of CI doesn't build everything anew.
        versionCode = 1
        versionName = System.getenv("VERSION")?.takeIf { it.isNotEmpty() } ?: "0.1.0"
    }

    signingConfigs {
        // Shared key, committed on purpose: every build has the same signature, so a new APK always installs over
        // the previous one. It proves nothing about who built the app.
        create("shared") {
            storeFile = file("shared.keystore")
            storePassword = "seer-shared"
            keyAlias = "seer"
            keyPassword = "seer-shared"
        }
        // A private key for releases, when CI has one (.github/scripts/android.sh).
        System.getenv("RELEASE_KEYSTORE_PATH")?.let { path ->
            create("release") {
                storeFile = file(path)
                storePassword = System.getenv("RELEASE_KEYSTORE_PASSWORD")
                keyAlias = "seer"
                keyPassword = System.getenv("RELEASE_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            versionNameSuffix = "-debug"
            signingConfig = signingConfigs.getByName("shared")
        }
        release {
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("shared")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_21
        targetCompatibility = JavaVersion.VERSION_21
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    testOptions {
        // Robolectric (the screenshot tests) needs the app's resources.
        unitTests.isIncludeAndroidResources = true
    }
}

// CI passes the number of the run as VERSION_CODE, so every build installs over the previous one. It goes into the
// packaged manifest only, and is read when the task runs: so it doesn't invalidate anything else.
val ciVersionCode = providers.environmentVariable("VERSION_CODE").map { it.toInt() + 1 }
tasks.configureEach {
    if (!name.matches(Regex("process\\w+ManifestForPackage"))) return@configureEach
    inputs.property("ciVersionCode", ciVersionCode).optional(true)
    val versionCode = ciVersionCode
    doLast {
        val code = versionCode.orNull ?: return@doLast
        outputs.files.asFileTree.matching { include("**/AndroidManifest.xml") }.forEach { manifest ->
            manifest.writeText(manifest.readText().replace(Regex("""android:versionCode="\d+""""), "android:versionCode=\"$code\""))
        }
    }
}

// The screenshots are slow, so they only run when asked for, and then alone:
// ./gradlew recordRoborazziDebug -Pscreenshots
val screenshots = providers.gradleProperty("screenshots").isPresent

// Robolectric would fetch its Android by itself, without a cache, and Maven Central then says "too many requests".
val robolectricAndroid = configurations.create("robolectricAndroid") { isTransitive = false }
val robolectricJars = tasks.register<Sync>("robolectricJars") {
    from(robolectricAndroid)
    into(layout.buildDirectory.dir("robolectric"))
}
tasks.withType<Test>().configureEach {
    maxHeapSize = "3g"
    // CI only keeps the log, so that has to say why a test failed.
    testLogging { exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL }
    if (screenshots) {
        dependsOn(robolectricJars)
        systemProperty("robolectric.offline", "true")
        systemProperty("robolectric.dependency.dir", layout.buildDirectory.dir("robolectric").get().asFile.path)
    }
    filter {
        isFailOnNoMatchingTests = false
        if (screenshots) includeTestsMatching("*.screenshots.*") else excludeTestsMatching("*.screenshots.*")
    }
}

// With SENTRY_AUTH_TOKEN (a numbered release in CI) R8's mapping goes to Sentry, so its stack traces have the names of
// the code. The plugin does nothing else: CrashReports.kt sets Sentry up.
val sentryUpload = !System.getenv("SENTRY_AUTH_TOKEN").isNullOrBlank()
sentry {
    org.set("theharmen")
    projectName.set("seer")
    includeProguardMapping.set(sentryUpload)
    autoUploadProguardMapping.set(sentryUpload)
    uploadNativeSymbols.set(false)
    includeSourceContext.set(false)
    includeDependenciesReport.set(false)
    telemetry.set(false)
    autoInstallation { enabled.set(false) }
    tracingInstrumentation { enabled.set(false) }
}

kotlin {
    jvmToolchain(21)
}

dependencies {
    implementation(project(":core:model"))
    implementation(project(":core:client"))
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.foundation)
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.core)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.okhttp)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.play.services.code.scanner)
    implementation(libs.sentry.android.core)
    implementation(libs.androidx.media3.exoplayer)
    implementation(libs.androidx.media3.exoplayer.hls)
    implementation(libs.androidx.media3.datasource.okhttp)
    implementation(libs.androidx.media3.session)
    implementation(libs.androidx.mediarouter)
    // The cast libraries ask for a version too old for the activity library.
    implementation(libs.androidx.fragment)
    implementation(libs.play.services.cast.framework)

    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    robolectricAndroid(libs.robolectric.android)
    testImplementation(libs.roborazzi)
    testImplementation(libs.roborazzi.compose)
    testImplementation(platform(libs.androidx.compose.bom))
    testImplementation(libs.androidx.compose.ui.test.junit4)
    debugImplementation(libs.androidx.compose.ui.test.manifest)
}
