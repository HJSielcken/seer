pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "seer"

// -PwebOnly builds and tests the shared Kotlin (core/) without the Android SDK.
if (providers.gradleProperty("webOnly").orNull != "true") include(":app")
include(":core:model")
include(":core:client")
