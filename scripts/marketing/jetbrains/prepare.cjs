// Adds the capture activity to the container's copy of the plugin.
const fs = require('node:fs');
const plugin = '/work/jetbrains-plugin/src/main';
const file = `${plugin}/resources/META-INF/plugin.xml`;
const descriptor = fs.readFileSync(file, 'utf8');
const extensions = '<extensions defaultExtensionNs="com.intellij">';
if (!descriptor.includes(extensions)) throw new Error('plugin.xml has no com.intellij extensions');
if (!descriptor.includes('marketing.CaptureActivity')) fs.writeFileSync(file, descriptor.replace(extensions, `${extensions}<postStartupActivity implementation="com.ezevillo.gitreview.marketing.CaptureActivity"/>`));
fs.mkdirSync(`${plugin}/kotlin/com/ezevillo/gitreview/marketing`, {recursive: true});
fs.copyFileSync('/src/scripts/marketing/jetbrains/CaptureActivity.kt', `${plugin}/kotlin/com/ezevillo/gitreview/marketing/CaptureActivity.kt`);
