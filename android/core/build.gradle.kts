plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kover)
    alias(libs.plugins.pitest)
}

kotlin { jvmToolchain(21) }

dependencies {
    testImplementation(kotlin("test"))
    testImplementation(platform(libs.junit.bom))
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.launcher)
}

tasks.test { useJUnitPlatform() }

kover.reports.verify.rule { minBound(80) }

pitest {
    pitestVersion.set(libs.versions.pitestCore)
    junit5PluginVersion.set(libs.versions.pitestJunit5)
    targetClasses.set(listOf("work.okamyuji.kaeruyo.core.*"))
    mutationThreshold.set(100)
    outputFormats.set(listOf("TEXT", "HTML"))
    timestampedReports.set(false)
}
