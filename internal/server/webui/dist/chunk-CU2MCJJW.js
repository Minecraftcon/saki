import{i as H}from"./chunk-3Z7D6QGJ.js";import{a as g,h as X,i as z}from"./chunk-3QKMK4EA.js";import{a as P}from"./chunk-Y7DUMVF3.js";var V="multiai_file_comments_v1";function se(){if(typeof localStorage>"u")return[];try{let s=localStorage.getItem(V);if(!s)return[];let n=JSON.parse(s);return Array.isArray(n)?n:[]}catch{return[]}}function J(s){if(!(typeof localStorage>"u"))try{localStorage.setItem(V,JSON.stringify(s))}catch{}}var I=se();function Y(){typeof document<"u"&&typeof document.dispatchEvent=="function"&&document.dispatchEvent(new CustomEvent("fileCommentsUpdated",{detail:{comments:I}}))}function G({filePath:s,startLine:n,endLine:t,selectedText:i="",comment:a,chatId:o=null}){if(!s||!a||!a.trim())throw new Error("filePath and comment text are required.");let e=s.replace(/\\/g,"/").replace(/^\.\//,"").trim(),l=o||H.currentChatId||"global",m={id:"comment_"+Date.now().toString(36)+"_"+Math.random().toString(36).slice(2,6),filePath:e,startLine:Math.min(n||1,t||1),endLine:Math.max(n||1,t||1),selectedText:(i||"").slice(0,1500).trim(),comment:a.trim(),chatId:l,createdAt:Date.now()};return I.push(m),J(I),Y(),m}function j(s=null,n=null){let t=I,i=n||H.currentChatId;if(i&&(t=t.filter(a=>!a.chatId||a.chatId===i||a.chatId==="global")),s){let a=s.replace(/\\/g,"/").replace(/^\.\//,"").trim();t=t.filter(o=>{let e=(o.filePath||"").replace(/\\/g,"/").replace(/^\.\//,"").trim();return e===a||e.endsWith("/"+a)||a.endsWith("/"+e)})}return t}function Z(s){if(!s)return!1;let n=I.length;return I=I.filter(t=>t.id!==s),I.length!==n?(J(I),Y(),!0):!1}function xe(s=null){let n=j(null,s);if(!n||n.length===0)return null;let t=`[USER CODE ANNOTATIONS & INLINE COMMENTS]:
`;return t+=`The user has highlighted specific lines of code in the workspace and left instructions/comments for you:

`,n.forEach((i,a)=>{let o=i.startLine===i.endLine?`line ${i.startLine}`:`lines ${i.startLine}\u2013${i.endLine}`;t+=`${a+1}. File: "${i.filePath}" (${o})
`,i.selectedText&&(t+=`   Selected Code:
   \`\`\`
   ${i.selectedText.replace(/\n/g,`
   `)}
   \`\`\`
`),t+=`   User Comment / Instruction: "${i.comment}"

`}),t+="Please examine, consider, and address these user comments during your execution and reasoning.",t.trim()}function F(s=""){let n=s.split(".").pop()?.toLowerCase()||"";switch(n){case"js":case"mjs":case"cjs":return{label:"JavaScript",shortBadge:"JS",icon:"file-code",color:"#f7df1e"};case"ts":return{label:"TypeScript",shortBadge:"TS",icon:"file-code",color:"#3178c6"};case"tsx":return{label:"React TSX",shortBadge:"TSX",icon:"file-code",color:"#00d8ff"};case"jsx":return{label:"React JSX",shortBadge:"JSX",icon:"file-code",color:"#00d8ff"};case"json":return{label:"JSON",shortBadge:"JSON",icon:"file-code",color:"#cbcb41"};case"css":case"scss":case"less":return{label:"CSS",shortBadge:"CSS",icon:"file-code",color:"#42a5f5"};case"html":case"htm":return{label:"HTML",shortBadge:"HTML",icon:"file-code",color:"#e34f26"};case"py":return{label:"Python",shortBadge:"PY",icon:"file-code",color:"#3572A5"};case"sh":case"bash":case"zsh":return{label:"Shell",shortBadge:"SH",icon:"terminal",color:"#89e051"};case"md":case"markdown":return{label:"Markdown",shortBadge:"MD",icon:"file-text",color:"#ffffff"};case"yml":case"yaml":return{label:"YAML",shortBadge:"YML",icon:"file-text",color:"#cb171e"};case"diff":case"patch":return{label:"Diff",shortBadge:"DIFF",icon:"git-commit",color:"#4ec9b0"};default:return{label:"Text",shortBadge:n.slice(0,4).toUpperCase()||"TXT",icon:"file",color:"#9ca3af"}}}function oe(s,n=1){if(!s||typeof s!="string")return{fileName:"",additions:0,deletions:0,hunks:[]};let t=s.split(/\r?\n/),i="",a=0,o=0,e=[],l=null,m=n,p=n;for(let h=0;h<t.length;h++){let r=t[h];if(r.startsWith("--- ")){let u=r.match(/^---\s+(?:[ab]\/)?(.+)$/);u&&!i&&(i=u[1].trim());continue}if(r.startsWith("+++ ")){let u=r.match(/^\+\+\+\s+(?:[ab]\/)?(.+)$/);u&&(i=u[1].trim());continue}let d=r.match(/^(@@\s+-\d+(?:,\d+)?\s+\+\d+(?:,\d+)?\s+@@)(.*)$/);if(d){let u=d[1].match(/-(\d+)(?:,\d+)?\s+\+(\d+)/);u&&(m=parseInt(u[1],10),p=parseInt(u[2],10));let c=(d[2]||"").trim();l={header:d[1].trim(),heading:c,oldStart:m,newStart:p,lines:[]},e.push(l);continue}l||(l={header:`@@ -${n} +${n} @@`,heading:"",oldStart:n,newStart:n,lines:[]},e.push(l)),r.startsWith("+")?(a++,l.lines.push({type:"add",sign:"+",oldLine:null,newLine:p,displayLine:p,text:r.slice(1)}),p++):r.startsWith("-")?(o++,l.lines.push({type:"del",sign:"-",oldLine:m,newLine:null,displayLine:m,text:r.slice(1)}),m++):(l.lines.push({type:"ctx",sign:" ",oldLine:m,newLine:p,displayLine:p,text:r.startsWith(" ")?r.slice(1):r}),m++,p++)}return{fileName:i,additions:a,deletions:o,hunks:e}}var D=new Map;async function re(s){if(!s)return[];let n=s.replace(/\\/g,"/").replace(/^\.\//,"").trim();if(D.has(n))return D.get(n);try{let t=await fetch(`/api/file/raw?path=${encodeURIComponent(n)}`);if(t.ok){let a=(await t.text()).split(/\r?\n/);return D.set(n,a),a}}catch{}return[]}function W({diffStr:s="",filePath:n="",title:t="",stats:i=null,startLine:a=1,maxHeight:o=600,hideWhitespace:e=!1,isCollapsible:l=!0,isCollapsed:m=!1}={}){let p=oe(s,a),h=n||p.fileName||t||"diff",r=h.replace(/\\/g,"/"),d=r.split("/").pop()||r,u=r.substring(0,r.length-d.length).replace(/\/$/,""),c=i?.additions??p.additions,v=i?.deletions??p.deletions,$=F(h),y="";if(typeof window<"u"&&typeof window.hljs<"u"){let b=h.split(".").pop()?.toLowerCase()||"",T=($?.label||b||"").toLowerCase().replace(/[^a-z0-9]/g,"");y=T&&window.hljs.getLanguage(T)?T:window.hljs.getLanguage(b)?b:""}let w="",f=0,M=[],k=1,A=1;p.hunks.forEach((b,T)=>{let R=T===0?Math.max(0,b.newStart-1):Math.max(0,b.newStart-k),ne=T===0?1:k;R>0&&(w+=`
                <div class="mv-hunk-divider" data-gap-start="${ne}" data-gap-count="${R}" data-file-path="${g(h)}">
                    <div class="mv-divider-line"></div>
                    <div class="mv-hunk-controls">
                        <button type="button" class="mv-hunk-pill" data-action="expand-all" title="Click to expand all ${R} lines">
                            +${R} more lines
                        </button>
                        <div class="mv-hunk-micro-btns">
                            <button type="button" class="mv-hunk-micro-btn" data-action="expand-up" title="Expand previous 10 lines">+10</button>
                            <button type="button" class="mv-hunk-micro-btn" data-action="expand-down" title="Expand next 10 lines">+10</button>
                        </div>
                    </div>
                </div>
            `),b.lines.forEach(L=>{if(e&&L.type!=="ctx"&&!(L.text||"").trim())return;f++;let ae=L.type==="add"?"mv-row-add":L.type==="del"?"mv-row-del":"mv-row-ctx",U=L.oldLine!==null&&L.oldLine!==void 0?String(L.oldLine):"",K=L.newLine!==null&&L.newLine!==void 0?String(L.newLine):"";(L.type==="add"||L.type==="del")&&M.push({type:L.type,lineIdx:f});let q=L.text?g(L.text):"&nbsp;";if(y&&L.text)try{q=window.hljs.highlight(L.text,{language:y,ignoreIllegals:!0}).value}catch{q=g(L.text)}w+=`
                <div class="mv-row ${ae}">
                    <div class="mv-gutter dual" aria-hidden="true">
                        <span class="mv-old-num">${U?g(U):"&nbsp;"}</span>
                        <span class="mv-new-num">${K?g(K):"&nbsp;"}</span>
                    </div>
                    <div class="mv-code-line">${q}</div>
                </div>
            `}),b.lines.some(L=>L.type==="add"||L.type==="del")&&(w+=`
                <div class="mv-hunk-actions" data-hunk-index="${T}" data-file-path="${g(h)}">
                    <span class="mv-hunk-actions-hint">Change ${T+1}:</span>
                    <button type="button" class="mv-hunk-action-btn accept" data-action="accept-file" data-file-path="${g(h)}" title="Accept modifications for this file">Accept</button>
                    <span class="mv-hunk-action-sep">\u2022</span>
                    <button type="button" class="mv-hunk-action-btn reject" data-action="reject-file" data-file-path="${g(h)}" title="Revert modifications for this file">Reject</button>
                </div>
            `);let _=b.lines[b.lines.length-1];_&&(_.newLine&&(k=_.newLine+1),_.oldLine&&(A=_.oldLine+1))});let C="";f>0&&M.forEach(b=>{let T=Math.min(100,Math.max(0,b.lineIdx/f*100));C+=`<div class="mv-minimap-tick ${b.type}" style="top: ${T.toFixed(1)}%;"></div>`});let E=encodeURIComponent(s),x=o==="none"?"":`style="max-height: ${o}px;"`;return`
        <div class="modern-viewer-window diff-mode ${m?"is-collapsed":""}" data-raw-diff="${E}" data-file-path="${g(h)}">
            <div class="mv-header" role="button" tabindex="0" title="Click to collapse or expand file diff">
                <div class="mv-header-left">
                    <span class="mv-lang-badge ${$.shortBadge.toLowerCase()}" style="--badge-color: ${$.color};">${$.shortBadge}</span>
                    <span class="mv-filename" title="${g(h)}">${g(d)}</span>
                    ${u?`<span class="mv-dirpath" title="${g(u)}">${g(u)}</span>`:""}
                </div>
                <div class="mv-header-right">
                    <div class="mv-stats">
                        ${c>0?`<span class="mv-stat add">+${c}</span>`:""}
                        ${v>0?`<span class="mv-stat del">-${v}</span>`:""}
                        ${c===0&&v===0?'<span class="mv-stat neutral">0</span>':""}
                    </div>
                    <button type="button" class="mv-btn mv-copy-btn" title="Copy diff" aria-label="Copy diff">
                        <i data-lucide="copy"></i>
                    </button>
                    ${l?`
                    <button type="button" class="mv-collapse-btn" title="Toggle diff view" aria-label="Toggle diff view">
                        <svg class="mv-chevron-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                            <polyline points="6 9 12 15 18 9"></polyline>
                        </svg>
                    </button>
                    `:""}
                </div>
            </div>
            <div class="mv-body" ${x}>
                <div class="mv-table">
                    ${w||'<div class="mv-empty">No diff changes detected.</div>'}
                </div>
                <div class="mv-minimap-bar" aria-hidden="true">
                    ${C}
                </div>
            </div>
        </div>
    `}function Ee({files:s=[],hideWhitespace:n=!1}={}){if(!Array.isArray(s)||s.length===0)return`
            <div class="diff-empty-state">
                <div class="diff-empty-icon"><i data-lucide="check-circle"></i></div>
                <div class="diff-empty-title">Working tree clean</div>
                <div class="diff-empty-sub">No unaccepted file modifications detected.</div>
            </div>
        `;let t=0,i=0;s.forEach(e=>{t+=Number(e.stats?.additions??e.additions)||0,i+=Number(e.stats?.deletions??e.deletions)||0});let a=`
        <div class="mv-review-summary-bar">
            <div class="mv-review-summary-info">
                <span class="mv-review-file-count">${s.length} ${s.length===1?"file":"files"} changed</span>
                <div class="mv-stats">
                    ${t>0?`<span class="mv-stat add">+${t}</span>`:""}
                    ${i>0?`<span class="mv-stat del">-${i}</span>`:""}
                </div>
            </div>
            <div class="mv-review-summary-actions">
                <button type="button" class="diff-action-btn secondary" id="reviewExpandAllBtn" title="Expand all file cards">Expand All</button>
                <button type="button" class="diff-action-btn secondary" id="reviewCollapseAllBtn" title="Collapse all file cards">Collapse All</button>
                <button type="button" class="diff-action-btn" id="reviewAcceptAllBtn" title="Accept all workspace modifications">Accept All</button>
                <button type="button" class="diff-action-btn secondary" id="reviewRevertAllBtn" title="Revert all workspace modifications">Revert All</button>
            </div>
        </div>
    `,o=s.map(e=>{let l=e.displayPath||e.path||"",m=e.diff||"";return W({diffStr:m,filePath:l,stats:e.stats||{additions:e.additions,deletions:e.deletions},maxHeight:"none",hideWhitespace:n,isCollapsible:!0})}).join("");return`
        <div class="mv-stacked-review-container">
            ${a}
            <div class="mv-stacked-cards-list">
                ${o}
            </div>
        </div>
    `}function le({code:s="",filePath:n="",startLine:t=1,isStreaming:i=!1}={}){let a=String(s).split(/\r?\n/),o=n||"file",e=F(o),l=j(o),m=new Map,p=new Set;Array.isArray(l)&&l.forEach(d=>{let u=m.get(d.endLine)||[];u.push(d),m.set(d.endLine,u);for(let c=d.startLine;c<=d.endLine;c++)p.add(c)});let h=a.map(d=>d?g(d):"&nbsp;");if(typeof window<"u"&&typeof window.hljs<"u"&&s)try{let d=o.split(".").pop()?.toLowerCase()||"";if(!["txt","text","log","out","plain","csv","tsv","env","diff","patch"].includes(d)){let c=(e?.label||d||"").toLowerCase().replace(/[^a-z0-9]/g,""),v=c&&window.hljs.getLanguage(c)?c:window.hljs.getLanguage(d)?d:"";if(v){let y=window.hljs.highlight(s,{language:v,ignoreIllegals:!0}).value.split(/\r?\n/);y.length===a.length&&(h=y.map(w=>w||"&nbsp;"))}else if(!i){let y=window.hljs.highlightAuto(s).value.split(/\r?\n/);y.length===a.length&&(h=y.map(w=>w||"&nbsp;"))}}}catch{}let r="";return a.forEach((d,u)=>{let c=t+u,v=h[u],y=p.has(c)?"mv-row mv-row-ctx has-user-comment":"mv-row mv-row-ctx";r+=`
            <div class="${y}" data-line="${c}">
                <div class="mv-gutter" aria-hidden="true">
                    <span class="mv-num">${c}</span>
                </div>
                <div class="mv-code-line">${v}</div>
            </div>
        `;let w=m.get(c);w&&w.length>0&&w.forEach(f=>{let M=f.startLine===f.endLine?`Line ${f.startLine}`:`Lines ${f.startLine}\u2013${f.endLine}`;r+=`
                    <div class="mv-inline-comment-card" data-comment-id="${f.id}">
                        <div class="mv-inline-comment-header">
                            <span class="mv-inline-comment-badge">${g(M)}</span>
                            <span class="mv-inline-comment-hint">Sent to model on next turn</span>
                            <button type="button" class="mv-inline-comment-del" data-comment-id="${f.id}" title="Remove comment">
                                <i data-lucide="x"></i>
                            </button>
                        </div>
                        <div class="mv-inline-comment-body">${g(f.comment)}</div>
                    </div>
                `})}),{rowsHtml:r,lineCount:a.length,langMeta:e}}function Te({code:s="",filePath:n="",startLine:t=1,maxHeight:i=600,isStreaming:a=!1}={}){let o=n||"file",e=o.split("/").pop()||o,{rowsHtml:l,lineCount:m,langMeta:p}=le({code:s,filePath:n,startLine:t,isStreaming:a});return`
        <div class="modern-viewer-window code-mode" data-raw-diff="${encodeURIComponent(s)}" data-file-path="${g(o)}">
            <div class="mv-header">
                <div class="mv-header-left">
                    <span class="mv-file-icon" style="color: ${p.color};">
                        <i data-lucide="${p.icon}"></i>
                    </span>
                    <span class="mv-filename" title="${g(o)}">${g(e)}</span>
                    <span class="mv-stat neutral">${m} lines</span>
                </div>
                <div class="mv-header-actions">
                    <button type="button" class="mv-btn mv-wrap-btn" title="Toggle Word Wrap" aria-label="Toggle word wrap">
                        <i data-lucide="wrap-text"></i>
                    </button>
                    <button type="button" class="mv-btn mv-copy-btn" title="Copy code" aria-label="Copy code">
                        <i data-lucide="copy"></i>
                        <span>Copy</span>
                    </button>
                </div>
            </div>
            <div class="mv-body" style="max-height: ${i}px;">
                <div class="mv-table">
                    ${l}
                </div>
            </div>
        </div>
    `}typeof document<"u"&&!document._mvContextMenuBound&&(document._mvContextMenuBound=!0,document.addEventListener("click",()=>{document.querySelectorAll(".mv-context-menu").forEach(s=>s.remove())}));function ce({win:s,filePath:n,startLine:t,endLine:i,selectedText:a}){s.querySelectorAll(".mv-inline-composer").forEach(d=>d.remove());let o=t===i?`Line ${t}`:`Lines ${t}\u2013${i}`,e=s.querySelector(`.mv-row[data-line="${i}"]`)||s.querySelector(".mv-table")?.lastElementChild,l=document.createElement("div");l.className="mv-inline-composer",l.innerHTML=`
        <div class="mv-inline-composer-header">
            <span class="mv-inline-composer-badge">${g(o)}</span>
            <span class="mv-inline-composer-title">Add instruction for AI model</span>
        </div>
        <textarea class="mv-inline-composer-input" placeholder="Type instructions or comments for these lines... (sent to AI on next turn)" rows="3"></textarea>
        <div class="mv-inline-composer-actions">
            <button type="button" class="mv-btn-comment-cancel">Cancel</button>
            <button type="button" class="mv-btn-comment-save">Save Comment</button>
        </div>
    `,e&&e.nextSibling?e.parentNode.insertBefore(l,e.nextSibling):e?e.parentNode.appendChild(l):s.querySelector(".mv-body")?.appendChild(l);let m=l.querySelector(".mv-inline-composer-input"),p=l.querySelector(".mv-btn-comment-save"),h=l.querySelector(".mv-btn-comment-cancel");m?.focus();let r=()=>{let d=m?.value?.trim();if(!d){l.remove();return}G({filePath:n,startLine:t,endLine:i,selectedText:a,comment:d}),l.remove(),typeof window<"u"&&window.rightPanel&&window.rightPanel.renderActiveTab()};p.addEventListener("click",r),h.addEventListener("click",()=>l.remove()),m.addEventListener("keydown",d=>{(d.ctrlKey||d.metaKey)&&d.key==="Enter"?(d.preventDefault(),r()):d.key==="Escape"&&l.remove()})}function Q(s=document){if(!s)return;s.querySelectorAll(".modern-viewer-window").forEach(e=>{if(e._mvBound)return;e._mvBound=!0;let l=e.querySelector(".mv-header");l&&l.addEventListener("click",r=>{r.target.closest(".mv-btn")||r.target.closest(".mv-copy-btn")||(e.classList.toggle("is-collapsed"),e.dataset.collapsed=e.classList.contains("is-collapsed")?"true":"false")});let m=e.querySelector(".mv-collapse-btn");m&&m.addEventListener("click",r=>{r.stopPropagation(),e.classList.toggle("is-collapsed"),e.dataset.collapsed=e.classList.contains("is-collapsed")?"true":"false"}),e.querySelectorAll(".mv-hunk-divider").forEach(r=>{let d=r.querySelector(".mv-hunk-controls");d&&d.addEventListener("click",async u=>{let c=u.target.closest("button");if(!c)return;u.stopPropagation();let v=c.getAttribute("data-action"),$=parseInt(r.dataset.gapStart,10),y=parseInt(r.dataset.gapCount,10),w=r.dataset.filePath||e.getAttribute("data-file-path")||"";if(!(isNaN($)||isNaN(y)||y<=0||!w)){c.disabled=!0,c.style.opacity="0.6";try{let f=await re(w);if(!f||f.length===0){c.disabled=!1,c.style.opacity="1";return}let M=F(w),k="";if(typeof window<"u"&&typeof window.hljs<"u"){let C=w.split(".").pop()?.toLowerCase()||"",E=(M?.label||C||"").toLowerCase().replace(/[^a-z0-9]/g,"");k=E&&window.hljs.getLanguage(E)?E:window.hljs.getLanguage(C)?C:""}let A=C=>{let E=C+1,x=f[C]??"",S=x?g(x):"&nbsp;";if(k&&x)try{S=window.hljs.highlight(x,{language:k,ignoreIllegals:!0}).value}catch{}let b=document.createElement("div");return b.className="mv-row mv-row-ctx mv-row-expanded",b.innerHTML=`
                            <div class="mv-gutter dual" aria-hidden="true">
                                <span class="mv-old-num">${E}</span>
                                <span class="mv-new-num">${E}</span>
                            </div>
                            <div class="mv-code-line">${S}</div>
                        `,b};if(v==="expand-all"){let C=document.createDocumentFragment();for(let E=0;E<y;E++){let x=$-1+E;x<f.length&&C.appendChild(A(x))}r.parentNode.insertBefore(C,r),r.remove()}else if(v==="expand-down"){let C=Math.min(10,y),E=document.createDocumentFragment();for(let S=0;S<C;S++){let b=$-1+S;b<f.length&&E.appendChild(A(b))}r.parentNode.insertBefore(E,r);let x=y-C;if(x<=0)r.remove();else{r.dataset.gapStart=String($+C),r.dataset.gapCount=String(x);let S=r.querySelector(".mv-hunk-pill");S&&(S.textContent=`+${x} more lines`),c.disabled=!1,c.style.opacity="1"}}else if(v==="expand-up"){let C=Math.min(10,y),E=$-1+(y-C),x=document.createDocumentFragment();for(let b=0;b<C;b++){let T=E+b;T>=0&&T<f.length&&x.appendChild(A(T))}r.nextSibling?r.parentNode.insertBefore(x,r.nextSibling):r.parentNode.appendChild(x);let S=y-C;if(S<=0)r.remove();else{r.dataset.gapCount=String(S);let b=r.querySelector(".mv-hunk-pill");b&&(b.textContent=`+${S} more lines`),c.disabled=!1,c.style.opacity="1"}}}catch(f){console.error("[DiffViewer] Hunk expansion error:",f),c.disabled=!1,c.style.opacity="1"}}})});let p=e.querySelector(".mv-copy-btn");p&&p.addEventListener("click",async r=>{r.stopPropagation();let d=decodeURIComponent(e.dataset.rawDiff||"");if(d)try{await navigator.clipboard.writeText(d);let u=p.innerHTML;p.innerHTML='<i data-lucide="check"></i><span>Copied</span>',p.classList.add("copied"),P(p),setTimeout(()=>{p.innerHTML=u,p.classList.remove("copied"),P(p)},2e3)}catch(u){console.error("Failed to copy content:",u)}});let h=e.querySelector(".mv-wrap-btn");h&&h.addEventListener("click",r=>{r.stopPropagation();let d=e.classList.toggle("word-wrap");h.classList.toggle("active",d)}),e.querySelectorAll(".mv-inline-comment-del").forEach(r=>{r.addEventListener("click",d=>{d.stopPropagation();let u=r.getAttribute("data-comment-id");if(u){Z(u);let c=r.closest(".mv-inline-comment-card");c&&c.remove(),typeof window<"u"&&window.rightPanel&&window.rightPanel.renderActiveTab()}})}),e.addEventListener("contextmenu",r=>{let d=e.getAttribute("data-file-path")||"";if(!d)return;let u=window.getSelection(),c=null,v=null,$="";if(u&&!u.isCollapsed){$=u.toString().trim();let k=u.anchorNode,A=u.focusNode;if(e.contains(k)||e.contains(A)){let C=(k?.nodeType===Node.ELEMENT_NODE?k:k?.parentElement)?.closest(".mv-row"),E=(A?.nodeType===Node.ELEMENT_NODE?A:A?.parentElement)?.closest(".mv-row"),x=C?.dataset?.line?parseInt(C.dataset.line,10):null,S=E?.dataset?.line?parseInt(E.dataset.line,10):null;x&&S?(c=Math.min(x,S),v=Math.max(x,S)):x?(c=x,v=x):S&&(c=S,v=S)}}if(!c){let k=r.target.closest(".mv-row");if(k&&k.dataset.line){let A=parseInt(k.dataset.line,10);isNaN(A)||(c=A,v=A)}}if(!c)return;r.preventDefault(),document.querySelectorAll(".mv-context-menu").forEach(k=>k.remove());let y=c===v?`Line ${c}`:`Lines ${c}\u2013${v}`,w=document.createElement("div");w.className="mv-context-menu",w.style.left=`${r.clientX}px`,w.style.top=`${r.clientY}px`,w.innerHTML=`
                <button type="button" class="mv-context-menu-item" id="mvAddCommentAction">
                    <i data-lucide="message-square-plus"></i>
                    <span>Add Comment (${g(y)})</span>
                </button>
            `,document.body.appendChild(w),P(w);let f=w.getBoundingClientRect();f.right>window.innerWidth&&(w.style.left=`${window.innerWidth-f.width-8}px`),f.bottom>window.innerHeight&&(w.style.top=`${window.innerHeight-f.height-8}px`);let M=w.querySelector("#mvAddCommentAction");M&&M.addEventListener("click",k=>{k.stopPropagation(),w.remove(),ce({win:e,filePath:d,startLine:c,endLine:v,selectedText:$})})}),e.querySelectorAll(".mv-hunk-action-btn").forEach(r=>{r.addEventListener("click",async d=>{d.stopPropagation();let u=r.getAttribute("data-action"),c=r.getAttribute("data-file-path")||e.getAttribute("data-file-path")||"";if(c){if(r.disabled=!0,r.style.opacity="0.5",u==="accept-file")try{let v=typeof window<"u"&&window.state?.currentChatId?window.state.currentChatId:"";if((await fetch("/api/history/accept",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({file:c,chatId:v})})).ok&&typeof window<"u"&&window.rightPanel){let y=window.rightPanel.tabs||[],w=c.replace(/\\/g,"/").replace(/^\.\//,"").trim();y.forEach(f=>{let M=(f.path||"").replace(/\\/g,"/").replace(/^\.\//,"").trim();f.type==="diff"&&(M===w||!c)&&(f.type="file",f.title=f.path.split("/").pop()||f.path,f.id=`file_${f.path}`,(window.rightPanel.activeTabId===f.id||window.rightPanel.activeTabId===`diff_${f.path}`)&&(window.rightPanel.activeTabId=f.id))}),window.rightPanel.renderTabStrip(),await window.rightPanel.checkWorkspaceChanges(),window.rightPanel.renderActiveTab(),document.dispatchEvent(new CustomEvent("unacceptedChangesUpdated"))}}catch(v){console.error("[DiffViewer] Accept error:",v)}else if(u==="reject-file")try{let v=typeof window<"u"&&window.state?.currentChatId?window.state.currentChatId:"";if((await fetch("/api/history/revert",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({file:c,chatId:v})})).ok&&typeof window<"u"&&window.rightPanel){let y=window.rightPanel.tabs||[],w=c.replace(/\\/g,"/").replace(/^\.\//,"").trim();y.forEach(f=>{let M=(f.path||"").replace(/\\/g,"/").replace(/^\.\//,"").trim();f.type==="diff"&&(M===w||!c)&&(f.type="file",f.title=f.path.split("/").pop()||f.path,f.id=`file_${f.path}`,(window.rightPanel.activeTabId===f.id||window.rightPanel.activeTabId===`diff_${f.path}`)&&(window.rightPanel.activeTabId=f.id))}),window.rightPanel.renderTabStrip(),await window.rightPanel.checkWorkspaceChanges(),window.rightPanel.renderActiveTab(),document.dispatchEvent(new CustomEvent("unacceptedChangesUpdated"))}}catch(v){console.error("[DiffViewer] Revert error:",v)}}})})});let t=s.querySelector("#reviewExpandAllBtn");t&&!t._mvBound&&(t._mvBound=!0,t.addEventListener("click",()=>{(t.closest(".mv-stacked-review-container")||s).querySelectorAll(".modern-viewer-window.diff-mode").forEach(l=>{l.classList.remove("is-collapsed"),l.dataset.collapsed="false"})}));let i=s.querySelector("#reviewCollapseAllBtn");i&&!i._mvBound&&(i._mvBound=!0,i.addEventListener("click",()=>{(i.closest(".mv-stacked-review-container")||s).querySelectorAll(".modern-viewer-window.diff-mode").forEach(l=>{l.classList.add("is-collapsed"),l.dataset.collapsed="true"})}));let a=s.querySelector("#reviewAcceptAllBtn");a&&!a._mvBound&&(a._mvBound=!0,a.addEventListener("click",async()=>{a.disabled=!0,a.style.opacity="0.5";try{let e=typeof window<"u"&&window.state?.currentChatId?window.state.currentChatId:"";(await fetch("/api/history/accept",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({chatId:e})})).ok&&typeof window<"u"&&window.rightPanel&&(await window.rightPanel.checkWorkspaceChanges(),window.rightPanel.renderActiveTab(),document.dispatchEvent(new CustomEvent("unacceptedChangesUpdated")))}catch(e){console.error("[DiffViewer] Accept all error:",e)}finally{a.disabled=!1,a.style.opacity="1"}}));let o=s.querySelector("#reviewRevertAllBtn");o&&!o._mvBound&&(o._mvBound=!0,o.addEventListener("click",async()=>{o.disabled=!0,o.style.opacity="0.5";try{let e=typeof window<"u"&&window.state?.currentChatId?window.state.currentChatId:"";(await fetch("/api/history/revert",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({chatId:e})})).ok&&typeof window<"u"&&window.rightPanel&&(await window.rightPanel.checkWorkspaceChanges(),window.rightPanel.renderActiveTab(),document.dispatchEvent(new CustomEvent("unacceptedChangesUpdated")))}catch(e){console.error("[DiffViewer] Revert all error:",e)}finally{o.disabled=!1,o.style.opacity="1"}}))}var B=null;function de(){return typeof mermaid<"u"?Promise.resolve(mermaid):B||(B=new Promise((s,n)=>{let t=document.createElement("script");t.src="/vendor/mermaid/mermaid.min.js",t.async=!0,t.onload=()=>{typeof mermaid<"u"?(mermaid.initialize({startOnLoad:!1,theme:"dark",securityLevel:"loose",fontFamily:"'JetBrains Mono', monospace",themeVariables:{darkMode:!0,background:"#181818",primaryColor:"#2563eb",primaryTextColor:"#f3f4f6",primaryBorderColor:"#3b82f6",lineColor:"#9ca3af",secondaryColor:"#1e293b",tertiaryColor:"#0f172a"}}),s(mermaid)):n(new Error("Mermaid loaded but window.mermaid undefined"))},t.onerror=i=>{B=null,n(new Error("Failed to load Mermaid library from CDN"))},document.head.appendChild(t)}),B)}typeof mermaid<"u"&&mermaid.initialize({startOnLoad:!1,theme:"dark",securityLevel:"loose",fontFamily:"'JetBrains Mono', monospace",themeVariables:{darkMode:!0,background:"#181818",primaryColor:"#2563eb",primaryTextColor:"#f3f4f6",primaryBorderColor:"#3b82f6",lineColor:"#9ca3af",secondaryColor:"#1e293b",tertiaryColor:"#0f172a"}});var N=null;typeof marked<"u"&&(marked.setOptions({gfm:!0,breaks:!0,pedantic:!1}),N=new marked.Renderer);function pe(s){if(!s||typeof s!="string")return"";let n=s.split(`
`).map(o=>o.trim()).filter(Boolean),t=[],i=1;for(let o of n){let e=o,l="pending";/^\[(done|completed|ok|x)\]/i.test(e)?(l="done",e=e.replace(/^\[(done|completed|ok|x)\]\s*/i,"")):/^\[(active|in-progress|running|current|\*)\]/i.test(e)?(l="active",e=e.replace(/^\[(active|in-progress|running|current|\*)\]\s*/i,"")):/^\[(pending|todo)\]/i.test(e)&&(l="pending",e=e.replace(/^\[(pending|todo)\]\s*/i,""));let m=i,p=e.match(/^(?:step\s+)?(?:\(?(\d+)\)?[\.\:\)]|\d+\.)\s*(.*)/i);if(p?(m=parseInt(p[1],10)||i,e=(p[2]||"").trim()):e=e.replace(/^[-*•]\s*/,"").trim(),!e)continue;let h=e,r="",d=e.match(/^([^:\-–—\n]+?)\s*[:\-–—]\s+(.+)$/);d&&d[1].trim().length<=60&&(h=d[1].trim(),r=d[2].trim()),t.push({num:m,title:h,desc:r,status:l}),i=m+1}if(t.length===0)return"";let a=t.map((o,e)=>{let l=e===t.length-1;return`
        <div class="stepper-item ${o.status}">
            <div class="stepper-rail">
                <div class="stepper-circle" title="Step ${o.num}">
                    ${o.status==="done"?'<i data-lucide="check" class="stepper-check-icon"></i>':o.num}
                </div>
                ${l?"":'<div class="stepper-line" aria-hidden="true"></div>'}
            </div>
            <div class="stepper-body">
                <div class="stepper-step-title">${g(o.title)}</div>
                ${o.desc?`<div class="stepper-step-desc">${g(o.desc)}</div>`:""}
            </div>
        </div>
        `}).join("");return`
    <div class="deepsearch-plan-card">
        <div class="deepsearch-plan-header">
            <i data-lucide="compass" class="deepsearch-plan-icon"></i>
            <span class="deepsearch-plan-title">Deep Research Plan</span>
            <span class="deepsearch-plan-badge">${t.length} Steps</span>
        </div>
        <div class="deepsearch-stepper">
            ${a}
        </div>
    </div>
    `}if(N){N.code=function(t,i){let a=typeof t=="object"?t.text:t,e=((typeof t=="object"?t.lang:i)||"").trim(),l=e.toLowerCase();if(l==="plan"||l==="stepper"||l==="deepsearch-plan")return pe(a);if(l==="diff"||l==="patch")return W({diffStr:a,title:"diff"});let m=!a.trim().includes(`
`),p=["html","xml","svg"].includes(l),h=l==="mermaid",r;try{r=e&&typeof hljs<"u"&&hljs.getLanguage(e)?hljs.highlight(a,{language:e}).value:typeof hljs<"u"?hljs.highlightAuto(a).value:g(a)}catch{r=g(a)}let d=encodeURIComponent(a);return h?`
            <div class="code-container mermaid-container" data-code="${d}">
                <div class="code-lang-header">
                    <div class="code-mode-pill" role="tablist">
                        <div class="code-mode-pill-thumb" aria-hidden="true"></div>
                        <button type="button" class="pill-btn active code-mode-diagram" role="tab" aria-selected="true">
                            <i data-lucide="git-merge"></i>
                            <span>Chart</span>
                        </button>
                        <button type="button" class="pill-btn code-mode-code" role="tab" aria-selected="false">
                            <i data-lucide="code"></i>
                            <span>Code</span>
                        </button>
                    </div>
                    <span class="code-lang-label">mermaid</span>
                    <div class="code-lang-line"></div>
                </div>
                <div class="code-bubble view-diagram">
                    <div class="code-bubble-inner">
                        <div class="mermaid-diagram-wrapper">
                            <div class="mermaid-target" data-chart="${d}">
                                <div class="mermaid-loading">Rendering chart...</div>
                            </div>
                        </div>
                        <pre class="mermaid-code-pre"><code class="hljs language-mermaid">${r}</code></pre>
                        <button class="code-copy-btn" data-code="${d}" type="button" title="Copy code">
                            <i data-lucide="copy"></i>
                        </button>
                    </div>
                </div>
            </div>
            `:`
            <div class="code-container" data-code="${d}">
                <div class="code-lang-header">
                    ${p?`
                    <div class="code-mode-pill" role="tablist">
                        <div class="code-mode-pill-thumb" aria-hidden="true"></div>
                        <button type="button" class="pill-btn active code-mode-code" role="tab" aria-selected="true">
                            <i data-lucide="code"></i>
                            <span>Code</span>
                        </button>
                        <button type="button" class="pill-btn code-mode-play" role="tab" aria-selected="false">
                            <i data-lucide="play"></i>
                            <span>Play</span>
                        </button>
                    </div>
                    `:""}
                    ${e?`<span class="code-lang-label">${g(e)}</span>`:""}
                    <div class="code-lang-line"></div>
                </div>
                <div class="code-bubble ${m?"single-line":""}">
                    <div class="code-bubble-inner">
                        <pre><code class="hljs ${e?"language-"+g(e):""}">${r}</code></pre>
                        ${p?'<iframe class="code-preview-frame" sandbox="allow-scripts allow-modals"></iframe>':""}
                        <button class="code-copy-btn" data-code="${d}" type="button" title="Copy code">
                            <i data-lucide="copy"></i>
                        </button>
                    </div>
                </div>
            </div>
        `};let s=new Set([".mp4",".webm",".ogg",".ogv",".mov",".m4v",".mkv",".avi",".mpg",".mpeg",".wmv",".flv",".3gp",".3gpp",".ts",".m2ts"]),n=new Set([".mp3",".wav",".m4a",".aac",".flac",".oga",".opus",".weba",".wma"]);N.image=function(t,i,a){let o=t,e=a||"",l=i||"";typeof t=="object"&&t!==null&&(o=t.href,e=t.text||"",l=t.title||""),typeof o=="string"&&(o=o.trim().replace(/^["'`<]+|["'`>]+$/g,"").trim()),typeof e=="string"&&(e=e.trim().replace(/^["'`]+|["'`]+$/g,"").trim()),typeof l=="string"&&(l=l.trim().replace(/^["'`]+|["'`]+$/g,"").trim());let m=o||"";if(m){let c=m.trim();/^(https?:|data:|blob:|\/api\/media[/?])/i.test(c)||(m=`/api/media?path=${encodeURIComponent(c)}`)}let p=g(m),h=g(e||""),r=g(l||""),u=("."+(o||"").split("?")[0].split("#")[0].replace(/^["'`<]+|["'`>]+$/g,"").split(".").pop()).toLowerCase();return s.has(u)?`
            <div class="ai-video-frame">
                <video class="ai-video-el" src="${p}" controls playsinline preload="metadata" title="${r||h||"Video"}">
                    Your browser does not support the video tag.
                </video>
                ${e?`<span class="ai-media-caption">${h}</span>`:""}
            </div>
            `:n.has(u)?`
            <div class="ai-audio-frame">
                <audio class="ai-audio-el" src="${p}" controls preload="metadata">
                    Your browser does not support the audio tag.
                </audio>
                ${e?`<span class="ai-media-caption">${h}</span>`:""}
            </div>
            `:`
        <div class="ai-img-frame" data-state="generating" data-src="${p}">
            <div class="ai-img-placeholder">
                <div class="ai-img-dots"></div>
                <div class="ai-img-sweep"></div>
                <span class="ai-img-size">1024 \xD7 1024</span>
            </div>
            <img class="ai-img-el" src="${p}" alt="${h||"Image"}" title="${r}" loading="eager" />
        </div>
        `},marked.use({renderer:N})}function me(s){let n=(s||"").trim().replace(/\n{3,}/g,`

`);if(!n)return"";if(typeof marked<"u"&&typeof marked.parse=="function")try{return marked.parse(n)}catch{return g(n)}return g(n)}function ee(s,n=""){if(!s||!s.trim())return"";let t=String(n||"").trim(),i=t?typeof t=="number"||!isNaN(Number(t))&&t!==""?`${t} seconds`:t:"a few seconds",a='<svg class="thought-brain-icon" viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" stroke-width="2" fill="none" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5a3 3 0 1 0-5.997.125 4 4 0 0 0-2.526 5.77 4 4 0 0 0 .556 6.588A4 4 0 1 0 12 18Z"/><path d="M12 5a3 3 0 1 1 5.997.125 4 4 0 0 1 2.526 5.77 4 4 0 0 1-.556 6.588A4 4 0 1 1 12 18Z"/><path d="M12 5v13"/><path d="M12 8h4"/><path d="M12 12h3"/><path d="M12 16h4"/><path d="M8 8h4"/><path d="M9 12h3"/><path d="M8 16h4"/></svg>',e=`<div class="thought-content">${me(s)}</div>`;return`<details class="thought-box" open${t?` data-duration="${g(t)}"`:""}><summary class="thought-summary"><span class="thought-header">${a}<span class="thought-label">Thought for ${g(i)}</span><span class="thought-chevron">\u203A</span></span></summary><div class="thought-body">${e}</div></details>`}function te(s){let n=(s||"").trim();return n=n.replace(/<\s*\/?\s*(?:f(?:o(?:l(?:l(?:o(?:w(?:u(?:p)?)?)?)?)?)?)?|fw\d*)[^>]*$/i,"").trim(),n=n.replace(/<[^>]*>?/g,"").trim(),n=n.replace(/^[-*•\d.)\]\s]+/,"").trim(),n=n.replace(/^(?:would\s+you\s+like\s+me\s+to|do\s+you\s+want\s+me\s+to|should\s+i)\s+/i,"Can you "),n=n.replace(/^(?:do\s+you\s+need\s+(?:help\s+with\s+)?|are\s+you\s+looking\s+(?:to\s+|for\s+)?)/i,"How to "),n.trim()}function ue(s){if(!s||typeof s!="string")return{cleanText:s||"",followups:[]};let n=[],t=/<\s*(?:followup|fw\d*)\s*>([\s\S]*?)(?:<\s*\/\s*(?:followup|fw\d*)\s*>|<\s*(?:followup|fw\d*)\s*\/\s*>)/gi,i=s.replace(t,(l,m)=>{let p=te(m);return p&&!n.includes(p)&&n.push(p),""}),a=/<\s*(?:followup|fw\d*)\s*>([\s\S]*)$/gi;i=i.replace(a,(l,m)=>{let p=te(m);return p&&p.length>3&&!n.includes(p)&&n.push(p),""}),i=i.replace(/\[FOLLOW-UP PROMPT SUGGESTIONS\]:?/gi,"");let o=/(?:[\r\n]+[ \t]*<[ \t]*(?:\/)?\s*(?:f(?:o(?:l(?:l(?:o(?:w(?:u(?:p)?)?)?)?)?)?)?|fw\d*)?[^>]*$)|(?:[ \t]*<[ \t]*(?:\/)?\s*(?:f(?:o(?:l(?:l(?:o(?:w(?:u(?:p)?)?)?)?)?)?)?|fw\d+)[^>]*$)/gi;i=i.replace(o,"");let e=/(?:[\r\n]+[ \t]*\[(?:F(?:O(?:L(?:L(?:O(?:W(?:-(?:U(?:P)?)?)?)?)?)?)?)?)?[^\]]*$)/gi;return i=i.replace(e,""),{cleanText:i.trimEnd(),followups:n}}function O(s){if(!s)return{content:"",title:null};let n=X(s);return n.title?{content:n.content,title:n.title}:{content:z(n.content),title:null}}function fe(s){let n=s||"";if(!n.trim())return{thoughtHtml:"",content:"",title:null,duration:"",followups:[]};let{cleanText:t,followups:i}=ue(n);n=t;let a=[],o="",e=/<details class="thought-box"([^>]*)>([\s\S]*?)<\/details>/gi,l;for(;(l=e.exec(n))!==null;){let u=l[1]||"",c=l[2]||"",v=u.match(/data-duration=["']([^"']*)["']/i);v&&v[1]&&(o=v[1]);let $=c.match(/<div class="thought-content">([\s\S]*?)<\/div>/i);($?$[1]:c).replace(/<[^>]+>/g,"").trim()&&a.push(l[0])}if(a.length>0){let u=n.replace(e,"").trim(),c=O(u);return{thoughtHtml:a.join(`

`),content:c.content,title:c.title,duration:o,followups:i}}let m=/<think>([\s\S]*?)(?:<\/think>|$)/gi,p=[];if(n=n.replace(m,(u,c)=>(c&&c.trim()&&p.push(c.trim()),"")),p.length>0){let u=ee(p.join(`

`),o);if(u){let c=O(n.trim());return{thoughtHtml:u,content:c.content,title:c.title,duration:o,followups:i}}}let h=/<details[^>]*>\s*<summary[^>]*>([\s\S]*?)<\/summary>([\s\S]*?)<\/details>/gi,r=[];if(n=n.replace(h,(u,c,v)=>/think|thought|reasoning/i.test(c)&&v&&v.trim()?(r.push(v.trim()),""):u),r.length>0){let u=ee(r.join(`

`),o);if(u){let c=O(n.trim());return{thoughtHtml:u,content:c.content,title:c.title,duration:o,followups:i}}}let d=O(n.trim());return{thoughtHtml:"",content:d.content,title:d.title,duration:"",followups:i}}function he(s){if(!s||typeof s!="string")return{text:s,mathBlocks:[]};let n=[],t=s.replace(/(```[\s\S]*?```|`[^`\n]+`)/g,a=>{let o=`@@@MULTI_AI_CODE_${n.length}@@@`;return n.push(a),o}),i=[];return t=t.replace(/\$\$([\s\S]+?)\$\$/g,(a,o)=>{let e=`@@@KATEX_BLOCK_${i.length}@@@`;return i.push({math:o.trim(),display:!0}),`

${e}

`}),t=t.replace(/\\\[([\s\S]+?)\\\]/g,(a,o)=>{let e=`@@@KATEX_BLOCK_${i.length}@@@`;return i.push({math:o.trim(),display:!0}),`

${e}

`}),t=t.replace(/\\begin\{(equation|align|gather|alignat|flalign|matrix|pmatrix|bmatrix|vmatrix|Vmatrix|cases)\*?\}([\s\S]+?)\\end\{\1\*?\}/g,a=>{let o=`@@@KATEX_BLOCK_${i.length}@@@`;return i.push({math:a.trim(),display:!0}),`

${o}

`}),t=t.replace(/(?:^|\n)\s*\[\s*([\s\S]*?\\[a-zA-Z]+[\s\S]*?)\s*\]\s*(?=\n|$)/g,(a,o)=>{let e=`@@@KATEX_BLOCK_${i.length}@@@`;return i.push({math:o.trim(),display:!0}),`

${e}

`}),t=t.replace(/\\\(([\s\S]+?)\\\)/g,(a,o)=>{let e=`@@@KATEX_INLINE_${i.length}@@@`;return i.push({math:o.trim(),display:!1}),e}),t=t.replace(/(?<![\$\\\w])\$([^\s\$](?:[^\$]*?[^\s\$])?)\$(?![\$\d\w])/g,(a,o)=>{let e=`@@@KATEX_INLINE_${i.length}@@@`;return i.push({math:o.trim(),display:!1}),e}),t=t.replace(/@@@MULTI_AI_CODE_(\d+)@@@/g,(a,o)=>n[parseInt(o,10)]),{text:t,mathBlocks:i}}function ge(s,n){if(!s||!n||n.length===0)return s;let t=s;return t=t.replace(/<p>\s*(@@@KATEX_BLOCK_\d+@@@)\s*<\/p>/g,"$1"),t=t.replace(/@@@KATEX_BLOCK_(\d+)@@@/g,(i,a)=>{let o=n[parseInt(a,10)];if(!o)return"";try{if(typeof katex<"u"&&typeof katex.renderToString=="function")return`<div class="katex-display-wrapper">${katex.renderToString(o.math,{displayMode:!0,throwOnError:!1})}</div>`}catch(e){console.warn("[KaTeX] Display math error:",e)}return`<div class="katex-display-wrapper">$$${g(o.math)}$$</div>`}),t=t.replace(/@@@KATEX_INLINE_(\d+)@@@/g,(i,a)=>{let o=n[parseInt(a,10)];if(!o)return"";try{if(typeof katex<"u"&&typeof katex.renderToString=="function")return`<span class="katex-inline-wrapper">${katex.renderToString(o.math,{displayMode:!1,throwOnError:!1})}</span>`}catch(e){console.warn("[KaTeX] Inline math error:",e)}return`<span class="katex-inline-wrapper">$${g(o.math)}$</span>`}),t}function ve(s){return s?s.replace(/!\[(.*?)\]\((.*?)\)/g,(n,t,i)=>{let a=(i||"").trim();if(!a||/^<.*>$/.test(a))return n;let o="",e=a,l=a.match(/\s+("[^"]*"|'[^']*')$/);return l&&(o=" "+l[1],e=a.slice(0,l.index).trim()),e=e.replace(/^["'`]+|["'`]+$/g,"").trim(),e.includes(" ")&&(e=`<${e}>`),`![${t}](${e}${o})`}):""}function _e(s){if(!s)return"";let{thoughtHtml:n,content:t}=fe(s),i="";if(t){let o=ve(t),{text:e,mathBlocks:l}=he(o),m=e.replace(/<\s*(?:plan|stepper)\s*>([\s\S]*?)<\s*\/\s*(?:plan|stepper)\s*>/gi,(p,h)=>`

\`\`\`plan
${h.trim()}
\`\`\`

`);if(typeof marked<"u"&&typeof marked.parse=="function")try{i=marked.parse(m)}catch{i=g(m)}else i=g(m);i=ge(i,l),i=i.replace(/<(video|audio|source|img)\b([^>]*?)>/gi,(p,h,r)=>{let d=r.replace(/\b(src|poster)\s*=\s*(["'])(.*?)\2/gi,(u,c,v,$)=>{let y=($||"").trim().replace(/^["'`<]+|["'`>]+$/g,"").trim();return y&&!/^(https?:|data:|blob:|\/api\/media[/?]|#)/i.test(y)?`${c}=${v}/api/media?path=${encodeURIComponent(y)}${v}`:u});return(h.toLowerCase()==="video"||h.toLowerCase()==="audio")&&!/\bcontrols\b/i.test(d)&&(d+=" controls playsinline"),`<${h}${d}>`})}let a="";return n&&i?a=`${n}
${i}`:n?a=n:a=i,typeof DOMPurify<"u"&&typeof DOMPurify.sanitize=="function"?DOMPurify.sanitize(a,{USE_PROFILES:{html:!0,svg:!0,mathMl:!0},ADD_TAGS:["details","summary","svg","path","polyline","line","circle","rect","math","semantics","mrow","annotation","mtext","mspace","mo","mi","mn","msub","msup","msubsup","mfrac","mroot","msqrt","mtable","mtr","mtd","munder","mover","munderover","video","audio","source","track","a"],ADD_ATTR:["target","rel","class","data-code","data-chart","data-state","data-src","sandbox","srcdoc","loading","style","open","viewBox","stroke","stroke-width","fill","stroke-linecap","stroke-linejoin","d","data-duration","xmlns","display","mathvariant","columnalign","rowspacing","columnspacing","controls","playsinline","preload","autoplay","muted","loop","poster","width","height","src","type","href","download"]}):a}function we(s){if(!s)return;s.querySelectorAll(".ai-video-frame").forEach(t=>{if(t.dataset.bound)return;t.dataset.bound="true";let i=t.querySelector(".ai-video-el");i&&i.addEventListener("error",()=>{let a=i.getAttribute("src")||i.currentSrc||"";if(!t.querySelector(".ai-media-error-notice")){let o=document.createElement("div");o.className="ai-media-error-notice",o.innerHTML=`
                    <span class="ai-media-error-text">Browser could not decode video stream.</span>
                    ${a?`<a class="ai-media-download-link" href="${a}" target="_blank" download>Direct file link</a>`:""}
                `,t.appendChild(o)}})})}function Be(s,n=!1){if(!s)return;we(s),s.querySelectorAll(".ai-img-frame").forEach(i=>{if(i.dataset.state==="ready"||i.dataset.state==="error")return;let a=i.querySelector(".ai-img-el"),o=i.querySelector(".ai-img-size"),e=()=>{a&&a.naturalWidth&&a.naturalHeight&&(o&&(o.textContent=`${a.naturalWidth} \xD7 ${a.naturalHeight}`),i.style.setProperty("--img-ar",`${a.naturalWidth} / ${a.naturalHeight}`))},l=()=>{e(),i.dataset.state="ready"},m=()=>{i.dataset.state="error"};if(a){if(a.complete&&a.naturalWidth>0){l();return}a.addEventListener("load",l,{once:!0}),a.addEventListener("error",m,{once:!0})}if(n){a&&a.complete&&a.naturalWidth>0?l():a&&a.complete&&!a.naturalWidth&&a.src?m():l();return}if(window.matchMedia&&window.matchMedia("(prefers-reduced-motion: reduce)").matches){l();return}i.dataset.animating!=="true"&&(i.dataset.animating="true",setTimeout(()=>{i.dataset.state!=="ready"&&i.dataset.state!=="error"&&(i.dataset.state="revealing")},1400),setTimeout(()=>{i.dataset.state!=="error"&&l()},2100))})}function Ne(s){Q(s),s.querySelectorAll(".code-container").forEach(n=>{if(n.dataset.bound)return;n.dataset.bound="true";let t=n.querySelector(".code-bubble"),i=decodeURIComponent(n.dataset.code||""),a=n.querySelector(".code-mode-diagram"),o=n.querySelector(".code-mode-play"),e=n.querySelector(".code-mode-code"),l=n.querySelector(".code-preview-frame"),m=n.querySelector(".code-copy-btn"),p=n.querySelector(".code-mode-pill"),h=n.querySelector(".code-mode-pill-thumb");function r(d){if(!p||!h||!d)return;let u=d.offsetLeft,c=d.offsetWidth;h.style.width=`${c}px`,h.style.transform=`translateX(${u}px)`}p&&h&&requestAnimationFrame(()=>{let d=p.querySelector(".pill-btn.active");d&&r(d)}),a&&e&&t&&(a.addEventListener("click",()=>{a.classList.add("active"),a.setAttribute("aria-selected","true"),e.classList.remove("active"),e.setAttribute("aria-selected","false"),t.classList.add("view-diagram"),r(a)}),e.addEventListener("click",()=>{e.classList.add("active"),e.setAttribute("aria-selected","true"),a.classList.remove("active"),a.setAttribute("aria-selected","false"),t.classList.remove("view-diagram"),r(e)})),o&&e&&l&&t&&(o.addEventListener("click",()=>{o.classList.add("active"),o.setAttribute("aria-selected","true"),e.classList.remove("active"),e.setAttribute("aria-selected","false"),t.classList.add("view-preview"),r(o),l.srcdoc||(l.srcdoc=i)}),e.addEventListener("click",()=>{e.classList.add("active"),e.setAttribute("aria-selected","true"),o.classList.remove("active"),o.setAttribute("aria-selected","false"),t.classList.remove("view-preview"),r(e)})),m&&m.addEventListener("click",async()=>{try{await navigator.clipboard.writeText(i),m.innerHTML='<i data-lucide="check"></i>',P(m),setTimeout(()=>{m.innerHTML='<i data-lucide="copy"></i>',P(m)},1500)}catch(d){console.error("Copy failed:",d)}})})}var ye=0;async function Re(s){if(!s)return;let n=s.querySelectorAll(".mermaid-target");if(n.length){try{await de()}catch(t){console.warn("[Mermaid] Could not load library:",t);return}for(let t of n){if(t.dataset.rendered==="true")continue;t.dataset.rendered="true";let i=decodeURIComponent(t.dataset.chart||"").trim();if(!i)continue;let a="mermaid-svg-"+ ++ye;try{let{svg:o}=await mermaid.render(a,i);t.innerHTML=o}catch(o){console.error("Mermaid render error:",o);let e=document.getElementById("d"+a)||document.getElementById(a);e&&e.remove(),t.innerHTML=`<div class="mermaid-error">\u26A0\uFE0F Diagram syntax error: ${g(o.message||o)}</div>`}}}}function Oe(s){if(!s)return;let n=typeof renderMathInElement=="function"?renderMathInElement:typeof window<"u"&&typeof window.renderMathInElement=="function"?window.renderMathInElement:null;if(n)try{n(s,{delimiters:[{left:"$$",right:"$$",display:!0},{left:"\\[",right:"\\]",display:!0},{left:"\\begin{equation}",right:"\\end{equation}",display:!0},{left:"\\begin{align}",right:"\\end{align}",display:!0},{left:"\\begin{gather}",right:"\\end{gather}",display:!0},{left:"\\begin{matrix}",right:"\\end{matrix}",display:!0},{left:"\\begin{pmatrix}",right:"\\end{pmatrix}",display:!0},{left:"\\begin{cases}",right:"\\end{cases}",display:!0},{left:"$",right:"$",display:!1},{left:"\\(",right:"\\)",display:!1}],throwOnError:!1,strict:!1,ignoredTags:["script","noscript","style","textarea","pre","code"]})}catch(i){console.warn("[KaTeX] renderMathInElement failed:",i)}let t=typeof katex<"u"&&typeof katex.renderToString=="function"?katex:typeof window<"u"&&window.katex&&typeof window.katex.renderToString=="function"?window.katex:null;if(t)try{let i=s.querySelectorAll("p, div, li, span");for(let a of i){if(a.closest("pre, code, .katex, .katex-display-wrapper, .katex-inline-wrapper")||a.querySelector(".katex, pre, code"))continue;let e=a.textContent.trim().match(/^\[\s*([\s\S]*?\\[a-zA-Z]+[\s\S]*?)\s*\]$/);if(e){let l=e[1].trim();try{a.innerHTML=`<div class="katex-display-wrapper">${t.renderToString(l,{displayMode:!0,throwOnError:!1})}</div>`}catch{}}}}catch(i){console.warn("[KaTeX] Bracket math pass failed:",i)}}export{xe as a,F as b,W as c,Ee as d,le as e,Te as f,Q as g,de as h,pe as i,me as j,ee as k,ue as l,fe as m,_e as n,we as o,Be as p,Ne as q,Re as r,Oe as s};
//# sourceMappingURL=chunk-CU2MCJJW.js.map
