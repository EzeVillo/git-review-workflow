import {COMMENTS_COPY as copy} from "../review/userCopy";

/** A compact editor form: VS Code exposes webview tabs, not custom modal dialogs. */
export function commentsComposerHtml(nonce: string): string {
    return `<!doctype html>
<html lang="en"><head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'nonce-${nonce}'">
<style>
* { box-sizing: border-box; }
html { color-scheme: light; }
html:has(body.vscode-dark), html:has(body.vscode-high-contrast) { color-scheme: dark; }
body {
    margin: 0; padding: 24px; min-height: 100vh;
    display: flex; align-items: center; justify-content: center;
    font-family: var(--vscode-font-family); font-size: var(--vscode-font-size);
    color: var(--vscode-foreground); background: var(--vscode-editor-background);
}
main {
    width: 100%; max-width: 640px; max-height: calc(100vh - 48px); overflow: auto;
    padding: 24px; border: 1px solid var(--vscode-widget-border, var(--vscode-panel-border, transparent));
    border-radius: 6px; background: var(--vscode-editorWidget-background, var(--vscode-editor-background));
    box-shadow: var(--vscode-shadow-lg, 0 4px 16px var(--vscode-widget-shadow, transparent));
}
h1 { margin: 0 0 20px; font-size: 16px; font-weight: 600; }
form { display: flex; flex-direction: column; gap: 16px; }
.field { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
select, textarea, button { font: inherit; }
select, textarea {
    display: block; width: 100%; min-width: 0; margin: 0;
    border: 1px solid var(--vscode-input-border, transparent); border-radius: 2px;
}
select, option {
    background: var(--vscode-dropdown-background, var(--vscode-input-background));
    color: var(--vscode-dropdown-foreground, var(--vscode-input-foreground));
}
select { min-height: 32px; padding: 5px 8px; border-color: var(--vscode-dropdown-border, var(--vscode-input-border, transparent)); }
textarea {
    height: clamp(140px, 28vh, 240px); min-height: 100px; padding: 8px 10px; resize: vertical;
    line-height: 1.5; background: var(--vscode-input-background); color: var(--vscode-input-foreground);
}
select:focus, textarea:focus, button:focus-visible { outline: 1px solid var(--vscode-focusBorder); outline-offset: -1px; }
select:disabled { opacity: .6; }
#context { max-height: 150px; overflow: auto; }
#warning { margin: 0; color: var(--vscode-descriptionForeground); line-height: 1.5; }
pre {
    margin: 0; padding: 8px 10px; white-space: pre-wrap; overflow-wrap: anywhere;
    font-family: var(--vscode-editor-font-family); font-size: var(--vscode-editor-font-size);
    background: var(--vscode-textCodeBlock-background, var(--vscode-editor-background));
    border: 1px solid var(--vscode-panel-border, transparent);
}
#warning:not([hidden]) + pre:not([hidden]) { margin-top: 10px; }
#error { margin: 0; color: var(--vscode-errorForeground); white-space: pre-wrap; overflow-wrap: anywhere; }
.actions { display: flex; justify-content: flex-end; gap: 8px; }
button {
    min-width: 80px; min-height: 32px; padding: 6px 14px; cursor: pointer;
    border: 1px solid var(--vscode-button-border, transparent); border-radius: 2px;
    background: var(--vscode-button-background); color: var(--vscode-button-foreground);
}
button:hover:not(:disabled) { background: var(--vscode-button-hoverBackground); }
button:disabled { opacity: .5; cursor: default; }
.secondary { background: var(--vscode-button-secondaryBackground); color: var(--vscode-button-secondaryForeground); }
.secondary:hover:not(:disabled) { background: var(--vscode-button-secondaryHoverBackground); }
#attachments { gap: 8px; }
.attach-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.attach-row span { color: var(--vscode-descriptionForeground); }
#images { display: flex; flex-wrap: wrap; gap: 8px; margin: 0; padding: 0; list-style: none; }
#images li {
    display: flex; flex-direction: column; gap: 4px; width: 112px; padding: 6px;
    border: 1px solid var(--vscode-panel-border, transparent); border-radius: 4px;
}
#images img { width: 100%; height: 72px; object-fit: contain; background: var(--vscode-editor-background); }
#images span { font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
#images button { min-width: 0; min-height: 24px; padding: 2px 6px; }
main.dragging { outline: 1px dashed var(--vscode-focusBorder); outline-offset: -4px; }
[hidden] { display: none !important; }
@media (max-width: 480px), (max-height: 560px) {
    body { padding: 12px; }
    main { padding: 16px; max-height: calc(100vh - 24px); }
    h1 { margin-bottom: 16px; }
    form { gap: 12px; }
}
</style></head><body>
<main aria-labelledby="title">
    <h1 id="title">${copy.add}</h1>
    <form id="form">
        <div class="field"><label for="scope">${copy.scope}</label><select id="scope"></select></div>
        <div id="context" hidden><p id="warning" role="status" hidden></p><pre id="preview" hidden></pre></div>
        <select id="destination" aria-label="${copy.destination}" hidden></select>
        <div class="field"><label for="text">${copy.body}</label><textarea id="text"></textarea></div>
        <div id="attachments" class="field" hidden>
            <div class="attach-row"><button id="attach" class="secondary" type="button">${copy.attach}</button><span>${copy.imageFormats}</span></div>
            <ul id="images" aria-label="${copy.images}"></ul>
        </div>
        <p id="error" role="alert" hidden></p>
        <div class="actions"><button id="cancel" class="secondary" type="button">${copy.cancel}</button><button id="save" type="submit" disabled>${copy.submit}</button></div>
    </form>
</main>
<script nonce="${nonce}">
const api=acquireVsCodeApi(),text=document.getElementById('text'),destination=document.getElementById('destination'),scope=document.getElementById('scope'),save=document.getElementById('save'),cancel=document.getElementById('cancel'),attach=document.getElementById('attach'),imageList=document.getElementById('images');let busy=false,capture,copy,canAttach=false,images=[];
function update(){save.disabled=busy||!destination.value||(!text.value.trim()&&!images.length);cancel.disabled=busy;destination.disabled=busy;scope.disabled=busy;text.readOnly=busy;attach.disabled=busy;for(const b of imageList.querySelectorAll('button'))b.disabled=busy;save.textContent=busy?copy.saving:copy.submit}
function showError(message){const error=document.getElementById('error');error.textContent=message||'';error.hidden=!message}
function renderImages(){imageList.replaceChildren();for(const image of images){const item=document.createElement('li'),img=document.createElement('img'),name=document.createElement('span'),remove=document.createElement('button');img.src=image.thumbnail;img.alt=image.name;name.textContent=image.name;name.title=image.name;remove.type='button';remove.className='secondary';remove.textContent=copy.removeImage;remove.onclick=()=>{if(!busy)api.postMessage({type:'remove',id:image.id})};item.append(img,name,remove);imageList.appendChild(item)}update()}
// The bytes go to the extension, which checks them and keeps the file.
function addFiles(files){if(!canAttach||busy)return false;let any=false;for(const file of files){if(!file||!file.type.startsWith('image/'))continue;any=true;if(file.size>5*1024*1024){showError(copy.imageTooLarge);continue}const reader=new FileReader();reader.onload=()=>{const data=String(reader.result).split(',')[1]||'';api.postMessage({type:'image',name:file.name||'image.png',data})};reader.readAsDataURL(file)}return any}
attach.onclick=()=>{if(!busy)api.postMessage({type:'pick'})};
text.addEventListener('paste',e=>{const items=[...(e.clipboardData?.items||[])];const files=items.filter(i=>i.kind==='file').map(i=>i.getAsFile());if(addFiles(files)&&!items.some(i=>i.type==='text/plain'))e.preventDefault()});
const main=document.querySelector('main');
document.addEventListener('dragover',e=>{if(!canAttach)return;e.preventDefault();main.classList.add('dragging')});
document.addEventListener('dragleave',e=>{if(e.target===document.documentElement||!e.relatedTarget)main.classList.remove('dragging')});
document.addEventListener('drop',e=>{if(!canAttach)return;e.preventDefault();main.classList.remove('dragging');addFiles([...(e.dataTransfer?.files||[])])});
function preview(){const block=document.getElementById('preview'),warning=document.getElementById('warning');block.hidden=scope.value!=='selection';block.textContent=block.hidden?'':capture.snippet||'';document.getElementById('context').hidden=block.hidden&&warning.hidden}
function scopeLabel(value){if(value==='general')return copy.general;return (value==='selection'?copy.selection:copy.file)+' · '+capture.path+(value==='selection'?':'+capture.start+(capture.startColumn!==undefined?':'+capture.startColumn:'')+'–'+capture.end+(capture.endColumn!==undefined?':'+capture.endColumn:''):'')+' ('+(capture.side==='base'?copy.baseSide:copy.headSide)+')'}
text.oninput=update;destination.onchange=update;scope.onchange=preview;
document.getElementById('form').onsubmit=e=>{e.preventDefault();if(save.disabled)return;busy=true;const error=document.getElementById('error');error.textContent='';error.hidden=true;update();api.postMessage({type:'save',kind:destination.value,text:text.value,scope:scope.value})};cancel.onclick=()=>{if(!busy)api.postMessage({type:'cancel'})};
text.onkeydown=e=>{if((e.ctrlKey||e.metaKey)&&e.key==='Enter'){e.preventDefault();save.click()}};document.onkeydown=e=>{if(e.key==='Escape'&&!busy){e.preventDefault();api.postMessage({type:'cancel'})}};
window.addEventListener('message',e=>{if(e.data.type==='images'){images=e.data.images;renderImages();showError(e.data.error)}if(e.data.type==='capture'){capture=e.data.capture;copy=e.data.copy;canAttach=!!e.data.attach;document.getElementById('attachments').hidden=!canAttach;destination.replaceChildren();if(e.data.destinations.length>1){const prompt=new Option(copy.destination,'',true,true);prompt.disabled=true;prompt.hidden=true;destination.add(prompt);}for(const kind of e.data.destinations)destination.add(new Option(kind==='local'?copy.localDestination:copy.sharedDestination,kind));destination.hidden=e.data.destinations.length===1;const warning=document.getElementById('warning');warning.textContent=[e.data.warning,capture&&capture.unversioned?copy.unversioned:''].filter(Boolean).join(' ');warning.hidden=!warning.textContent;scope.textContent='';for(const value of e.data.scopes){const option=document.createElement('option');option.value=value;option.textContent=scopeLabel(value);scope.appendChild(option)}preview();update()}if(e.data.type==='error'){busy=false;const error=document.getElementById('error');error.textContent=e.data.text;error.hidden=!e.data.text;update()}});api.postMessage({type:'ready'});text.focus();
</script></body></html>`;
}
