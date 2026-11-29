// No-Game for Android (docs/android/DESIGN.md). The app's logic is the
// Go core (package mobile), bound as app/libs/nogame-core.aar by
// gomobile; CI builds it first (.github/workflows/ci.yml, "Android").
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
rootProject.name = "No-Game"
include(":app")
