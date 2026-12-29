#!/bin/sh
# Builds the plugin of this checkout with the capture activity, and records the
# review in IntelliJ IDEA. The render runs afterwards, without the IDE.
set -eu
mkdir -p /work/bin /work/jetbrains-plugin /output
cp /src/cli/build/linux/git-review /work/bin/git-review
chmod +x /work/bin/git-review
cp -R /src/contracts /work/
(cd /src/jetbrains-plugin && tar cf - --exclude=./build --exclude=./.gradle --exclude=./.intellijPlatform --exclude=./.kotlin .) | tar xf - -C /work/jetbrains-plugin
sed -i 's/\r$//' /work/jetbrains-plugin/gradlew
node /src/scripts/marketing/jetbrains/prepare.cjs
export PATH="/opt/openjdk/bin:$PATH" DISPLAY=:99 LANG=C.UTF-8
(cd /work/jetbrains-plugin && sh gradlew --no-daemon buildPlugin -x buildSearchableOptions --console=plain)
sh /src/scripts/marketing/jetbrains/launch.sh &
for i in $(seq 1 180); do [ -f /tmp/jb-ready ] && break; sleep 1; done
sleep 6
exec node /src/scripts/marketing/jetbrains/capture.cjs
