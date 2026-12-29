#!/bin/sh
# Opens IntelliJ IDEA with the built plugin in a throwaway profile, on the
# disposable pull request. Needs `gradlew buildPlugin` first.
set -eu
plugin=/work/jetbrains-plugin
pin() { sed -n "s/^$1 *= *//p" "$plugin/gradle.properties" | tr -d '\r'; }
ide=/work/ide
if [ ! -x "$ide/bin/idea" ]; then
    cached=$(find /root/.gradle/caches -type f -path "*$(pin platformVersion)*/bin/idea.sh" -print -quit)
    if [ -z "$cached" ]; then
        echo "IntelliJ IDEA $(pin platformVersion) is not in the Gradle cache. Build the capture plugin first." >&2
        exit 1
    fi
    # The IDE writes next to itself, and Gradle rejects a cache that changed.
    cp -R "${cached%/bin/idea.sh}" "$ide"
fi
rm -rf /film /tmp/jb-*
mkdir -p /film/plugins /film/config/options
export PATH="/work/bin:$PATH"
node -e '
const {createFixture} = require("/src/scripts/marketing/fixture.cjs"), fs = require("node:fs"), cp = require("node:child_process");
const repo = createFixture("/film", "/output");
fs.appendFileSync(repo + "/.git/info/exclude", "\n.idea/\n");
fs.mkdirSync(repo + "/.idea");
fs.writeFileSync(repo + "/.idea/vcs.xml", "<project version=\"4\"><component name=\"VcsDirectoryMappings\"><mapping directory=\"$PROJECT_DIR$\" vcs=\"Git\"/></component></project>");
fs.writeFileSync("/output/session.json", JSON.stringify({repo, version: process.argv[1], before: cp.execFileSync("git", ["rev-parse", "origin/rate-limit"], {cwd: repo, encoding: "utf8"}).trim()}));
' "$(pin pluginVersion)"
(cd /film/plugins && /opt/openjdk/bin/jar xf "$plugin/build/distributions/git-review-workflow-$(pin pluginVersion).zip")
printf 'idea.config.path=/film/config\nidea.system.path=/film/system\nidea.plugins.path=/film/plugins\nidea.log.path=/film/log\nidea.trust.all.projects=true\nidea.initially.ask.config=never\nide.show.tips.on.startup.default.value=false\n' > /film/idea.properties
# The privacy flags are the ones that the IntelliJ Platform Gradle Plugin sets
# for `runIde`: a throwaway IDE without the first-run dialogs.
{ cat "$ide/bin/idea64.vmoptions"; printf -- '-Dide.ui.scale=1.35\n-Dide.open.readme.md.on.startup=false\n-Djb.consents.confirmation.enabled=false\n-Djb.privacy.policy.text=<!--999.999-->\n-Dide.no.platform.update=true\n-Dnosplash=true\n'; } > /film/idea.vmoptions
printf '<application><component name="GeneralSettings"><option name="showTipsOnStartup" value="false"/><option name="confirmExit" value="false"/></component></application>' > /film/config/options/ide.general.xml
printf 'com.intellij.ml.llm\ncom.jetbrains.ai\n' > /film/config/disabled_plugins.txt
printf "PS1='\$ '\n" > /root/.bashrc
rm -f /tmp/.X99-lock
Xvfb :99 -screen 0 1600x900x24 -ac > /tmp/xvfb.log 2>&1 &
export DISPLAY=:99 IDEA_PROPERTIES=/film/idea.properties IDEA_VM_OPTIONS=/film/idea.vmoptions SHELL=/bin/bash
sleep 1
# The IDE fills the screen without a title bar; its dialogs keep theirs.
mkdir -p /root/.config/openbox
sed 's|</applications>|<application type="normal"><decor>no</decor><maximized>yes</maximized></application></applications>|; s|<name>Clearlooks</name>|<name>Onyx</name>|' /etc/xdg/openbox/rc.xml > /root/.config/openbox/rc.xml
openbox > /tmp/openbox.log 2>&1 &
exec "$ide/bin/idea" /film/login-service > /tmp/idea.log 2>&1
