#!/bin/sh
# Builds the tablet app and puts it where the PC program picks it up. Needs: aapt, zipalign, apksigner, dalvik-exchange (dx),
# a Java 8 compiler and the Android 6.0 (API 23) platform. On Ubuntu they are all apt packages.
set -e
cd "$(dirname "$0")"
JAR=${ANDROID_JAR:-/usr/lib/android-sdk/platforms/android-23/android.jar}
JAVAC=${JAVAC:-/usr/lib/jvm/java-8-openjdk-amd64/bin/javac}
OUT=$(mktemp -d)
mkdir "$OUT/classes"
"$JAVAC" -nowarn -source 1.7 -target 1.7 -bootclasspath "$JAR" -d "$OUT/classes" $(find src -name '*.java')
dalvik-exchange --dex --output="$OUT/classes.dex" "$OUT/classes"
aapt package -f -M AndroidManifest.xml -S res -I "$JAR" -F "$OUT/raw.apk"
(cd "$OUT" && aapt add raw.apk classes.dex >/dev/null)
zipalign -f 4 "$OUT/raw.apk" "$OUT/aligned.apk"
[ -f signing.jks ] || keytool -genkeypair -keystore signing.jks -storepass pcdeck -keypass pcdeck -alias pcdeck \
  -keyalg RSA -keysize 2048 -validity 10950 -dname "CN=Perch" 
apksigner sign --ks signing.jks --ks-pass pass:pcdeck --min-sdk-version 21 --out ../cmd/perch/tablet.apk "$OUT/aligned.apk"
rm -rf "$OUT" ../cmd/perch/tablet.apk.idsig
