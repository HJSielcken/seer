# kotlinx.serialization, OkHttp and Coil bring their own rules.
-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile
-dontwarn org.slf4j.**

# The QR scanner (ML Kit) makes its parts by the class names in the manifest. The rule it brings keeps those classes, but
# since AGP 9 no longer their constructors, and then scanning crashes in a release.
-keep class * implements com.google.firebase.components.ComponentRegistrar {
    <init>();
}
