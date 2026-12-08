plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

val mapsApiKey = providers.environmentVariable("MAPS_API_KEY")
    .orElse(providers.gradleProperty("MAPS_API_KEY"))
    .getOrElse("")

// Release signing is injected only from the environment (CI secrets) or a local, uncommitted
// ~/.gradle/gradle.properties. Nothing secret lives in the repository (ADR 0027).
fun releaseSetting(name: String): String = providers.environmentVariable(name)
    .orElse(providers.gradleProperty(name))
    .getOrElse("")
val releaseKeystoreFile = releaseSetting("ORBIT_ANDROID_KEYSTORE_FILE")
val releaseKeystorePassword = releaseSetting("ORBIT_ANDROID_KEYSTORE_PASSWORD")
val releaseKeyAlias = releaseSetting("ORBIT_ANDROID_KEY_ALIAS")
val releaseKeyPassword = releaseSetting("ORBIT_ANDROID_KEY_PASSWORD")
val releaseSigningValues = listOf(releaseKeystoreFile, releaseKeystorePassword, releaseKeyAlias, releaseKeyPassword)
val releaseSigningConfigured = releaseSigningValues.all { it.isNotBlank() }
if (!releaseSigningConfigured && releaseSigningValues.any { it.isNotBlank() }) {
    throw GradleException(
        "Partial release signing configuration: set all of ORBIT_ANDROID_KEYSTORE_FILE, " +
            "ORBIT_ANDROID_KEYSTORE_PASSWORD, ORBIT_ANDROID_KEY_ALIAS, ORBIT_ANDROID_KEY_PASSWORD or none.",
    )
}
// Nightly/CI builds override the version code so installed builds can upgrade in place.
val versionCodeOverride = releaseSetting("ORBIT_VERSION_CODE").toIntOrNull()

// Build identity (ADR 0028). CI stamps channel/base version/commit; an unstamped local build is
// a debug build of the latest reachable release tag, falling back to the repository VERSION file.
val semverPattern = Regex("""^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$""")
val buildChannel = releaseSetting("ORBIT_BUILD_CHANNEL").ifBlank { "debug" }
if (buildChannel !in setOf("release", "nightly", "debug")) {
    throw GradleException("ORBIT_BUILD_CHANNEL must be release, nightly or debug")
}
val buildCommit = if (buildChannel == "debug") "" else releaseSetting("ORBIT_BUILD_COMMIT")
if (buildChannel != "debug" && !Regex("^[0-9a-f]{40}$").matches(buildCommit)) {
    throw GradleException("Release and nightly builds require ORBIT_BUILD_COMMIT to be a full lowercase commit SHA")
}
val latestReleaseTag: String? = runCatching {
    providers.exec {
        commandLine("git", "describe", "--tags", "--abbrev=0", "--match", "v[0-9]*.[0-9]*.[0-9]*")
        isIgnoreExitValue = true
    }.standardOutput.asText.get().trim().removePrefix("v")
}.getOrNull()?.takeIf { semverPattern.matches(it) }
val baseVersion = releaseSetting("ORBIT_BASE_VERSION").ifBlank {
    latestReleaseTag ?: rootProject.file("../VERSION").readText().trim()
}
if (!semverPattern.matches(baseVersion)) {
    throw GradleException("Orbit base version must be MAJOR.MINOR.PATCH, got \"$baseVersion\"")
}
val orbitVersionName = when (buildChannel) {
    "release" -> "$baseVersion-release"
    "nightly" -> "$baseVersion-nightly-${buildCommit.take(7)}"
    else -> "$baseVersion-debug"
}

android {
    // Keep the source/R namespace stable; applicationId is the user-selected install/key identity.
    namespace = "dev.orbit.selfhosted"
    compileSdk = 37
    buildToolsVersion = "37.0.0"
    defaultConfig {
        applicationId = "dev.destinysoul.orbit"
        minSdk = 26
        targetSdk = 37
        versionCode = versionCodeOverride ?: 1
        versionName = orbitVersionName
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        manifestPlaceholders["MAPS_API_KEY"] = mapsApiKey
        buildConfigField("boolean", "MAPS_API_KEY_CONFIGURED", mapsApiKey.isNotBlank().toString())
        buildConfigField("String", "ORBIT_BUILD_CHANNEL", "\"$buildChannel\"")
        buildConfigField("String", "ORBIT_BUILD_COMMIT", "\"$buildCommit\"")
    }
    signingConfigs {
        if (releaseSigningConfigured) {
            create("release") {
                storeFile = file(releaseKeystoreFile)
                storePassword = releaseKeystorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }
    buildTypes {
        release {
            // Without signing values the release APK stays unsigned (app-release-unsigned.apk).
            if (releaseSigningConfigured) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}
dependencies {
    implementation(platform("androidx.compose:compose-bom:2025.04.01"))
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.navigation:navigation-compose:2.8.9")
    implementation("androidx.datastore:datastore-preferences:1.3.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("com.google.android.gms:play-services-maps:20.1.0")
    implementation("com.google.android.gms:play-services-code-scanner:16.1.0")
    implementation("org.unifiedpush.android:connector:3.3.2")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    // Local QR rendering for invitation links (encode only, no network). Pinned stable release.
    implementation("com.google.zxing:core:3.5.3")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
    androidTestImplementation(platform("androidx.compose:compose-bom:2025.04.01"))
    androidTestImplementation("androidx.compose.ui:ui-test-junit4")
    androidTestImplementation("androidx.test.ext:junit:1.3.0")
    androidTestImplementation("androidx.test:rules:1.7.0")
    androidTestImplementation("androidx.test:runner:1.7.0")
    androidTestImplementation("androidx.test.espresso:espresso-core:3.7.0")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
}
