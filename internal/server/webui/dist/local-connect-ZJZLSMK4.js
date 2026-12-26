import{h,i as w}from"./chunk-ERTGXJR3.js";import"./chunk-CU2MCJJW.js";import"./chunk-EZ6AYRXA.js";import"./chunk-3Z7D6QGJ.js";import"./chunk-3QKMK4EA.js";import{a as T}from"./chunk-Y7DUMVF3.js";var B="local_base_url",M="local_api_format",x="local_gen_opts",q=[{id:"kobold",label:"KoboldCPP",badge:"api/v1",hint:"Standard endpoint"},{id:"openai",label:"OpenAI-compat",badge:"v1/",hint:"LM Studio, LocalAI"},{id:"llama",label:"llama.cpp",badge:"chat/completions",hint:"Bare server"},{id:"vllm",label:"vLLM",badge:"v1/",hint:"vLLM server"},{id:"ollama",label:"Ollama",badge:"api/chat",hint:"Native API"}],P=null;function U(){try{return sessionStorage.getItem(B)||null}catch{return null}}function V(){return U()}function F(){try{sessionStorage.removeItem(B),sessionStorage.removeItem(M),sessionStorage.removeItem(x)}catch{}}function Z(){F()}function j(e,l,c={}){try{sessionStorage.setItem(B,e),sessionStorage.setItem(M,l),sessionStorage.setItem(x,JSON.stringify(c))}catch{}}function N(){try{return JSON.parse(sessionStorage.getItem(x)||"{}")}catch{return{}}}async function Y(e){return H(e)}async function H(e){try{let l=await fetch("/api/local/session");if(!l.ok)return!1;let c=await l.json();if(!c.base_url)return!1;let a=await fetch("/api/local/probe",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(c)});if(!a.ok)return!1;let n=await a.json();if(n.success){if(c.compactor_model)try{localStorage.setItem("multiai_compactor_model",c.compactor_model);let r=N();r.compactor_model=c.compactor_model,sessionStorage.setItem(x,JSON.stringify(r))}catch{}return R(n),typeof e=="function"&&e(n),!0}}catch{}return!1}function Q(e){$(e)}function X(e){$(e)}function ee(e){$(e)}function $(e){P=e,z()}function z(){document.getElementById("localConnectModal")?.remove(),document.getElementById("localConnectBackdrop")?.remove(),document.getElementById("koboldConnectModal")?.remove(),document.getElementById("koboldConnectBackdrop")?.remove();let e=document.createElement("div");e.id="localConnectBackdrop",e.className="kobold-backdrop",e.addEventListener("click",L);let l=V()||"http://localhost:5001",c=sessionStorage.getItem(M)||"kobold",a=N(),n=document.createElement("div");n.id="localConnectModal",n.className="kobold-modal local-connect-modal",n.setAttribute("role","dialog"),n.setAttribute("aria-modal","true"),n.setAttribute("aria-labelledby","localModalTitle"),n.innerHTML=`
        <div class="kobold-modal-header">
            <div>
                <h2 id="localModalTitle" class="kobold-modal-title">Connect Local Model</h2>
                <p class="kobold-modal-subtitle">KoboldCPP, llama.cpp, vLLM, Ollama, or OpenAI-compatible server</p>
            </div>
            <button class="kobold-close-btn" id="localModalClose" aria-label="Close">
                <i data-lucide="x"></i>
            </button>
        </div>

        <div class="kobold-modal-body local-connect-body">

            <!-- Base URL -->
            <div class="lc-field-group">
                <label class="lc-label" for="localUrlInput">
                    Server Address
                </label>
                <div class="kobold-input-row">
                    <input
                        id="localUrlInput"
                        class="kobold-input"
                        type="url"
                        placeholder="http://localhost:5001"
                        value="${l}"
                        autocomplete="url"
                        spellcheck="false"
                    />
                </div>
            </div>

            <!-- API Format -->
            <div class="lc-field-group">
                <label class="lc-label">
                    Server Type
                </label>
                <div class="lc-format-grid">
                    ${q.map(o=>`
                        <label class="lc-format-chip ${o.id===c?"is-selected":""}" data-format="${o.id}">
                            <input type="radio" name="localApiFormat" value="${o.id}" ${o.id===c?"checked":""} />
                            <div class="lc-format-header">
                                <span class="lc-format-label">${o.label}</span>
                                <span class="lc-format-badge">${o.badge}</span>
                            </div>
                            <span class="lc-format-hint">${o.hint}</span>
                        </label>
                    `).join("")}
                </div>
            </div>

            <!-- Custom System Prompt -->
            <div class="lc-field-group">
                <label class="lc-label" for="localSystemPromptInput">
                    System Instructions <span class="lc-label-tag">Optional</span>
                </label>
                <textarea
                    id="localSystemPromptInput"
                    class="kobold-textarea"
                    rows="2"
                    placeholder="Custom directives prepended to system instructions for this local model..."
                    spellcheck="false"
                >${a.system_prompt||""}</textarea>
            </div>

            <!-- Context Compactor (Use different model for compaction) -->
            <div class="lc-field-group">
                <label class="lc-label" for="lcCompactorTrigger">
                    Context Compactor <span class="lc-label-tag">Optional</span>
                </label>
                <div class="lc-compactor-picker" id="lcCompactorPicker">
                    <div class="lc-compactor-trigger" id="lcCompactorTrigger" role="combobox" tabindex="0" aria-haspopup="listbox" aria-expanded="false">
                        <span class="lc-compactor-text" id="lcCompactorCurrentLabel">Default (Active Local Model)</span>
                        <div class="lc-compactor-actions">
                            <span class="lc-compactor-clear-btn" id="lcCompactorClearBtn" role="button" tabindex="0" title="Reset to default compactor" aria-label="Reset to default compactor">&times;</span>
                            <span class="lc-compactor-arrow" aria-hidden="true"></span>
                        </div>
                    </div>
                    <input type="hidden" id="lcCompactorSelect" value="" />

                    <div class="lc-compactor-menu" id="lcCompactorMenu" role="listbox">
                        <div class="lc-compactor-search-wrap">
                            <input type="text" class="lc-compactor-search" id="lcCompactorSearch" placeholder="Search model or provider\u2026" autocomplete="off" spellcheck="false" />
                        </div>
                        <div class="lc-compactor-options" id="lcCompactorOptionsList"></div>
                    </div>
                </div>
                <span class="lc-format-hint">
                    Select any configured model to run context compaction instead of this local model.
                </span>
            </div>

            <!-- Generation Controls (collapsible) -->
            <details class="lc-advanced" id="lcAdvancedDetails" ${Object.keys(a).some(o=>o!=="system_prompt"&&a[o]!==null&&a[o]!=="")?"open":""}>
                <summary class="lc-advanced-toggle">
                    <i data-lucide="sliders" style="width: 14px; height: 14px;"></i>
                    Sampling Parameters
                    <span class="lc-advanced-badge">Optional</span>
                    <i data-lucide="chevron-down" class="lc-chevron"></i>
                </summary>

                <div class="lc-advanced-content">
                    <div class="lc-gen-grid">
                        <div class="lc-gen-field">
                            <label class="lc-gen-label" for="lcTemperature">
                                <span>Temperature</span>
                                <span class="lc-gen-value" id="lcTemperatureVal">${a.temperature??""}</span>
                            </label>
                            <div class="lc-range-row">
                                <input type="range" id="lcTemperatureRange" class="lc-range"
                                    min="0" max="2" step="0.05"
                                    value="${a.temperature??1}" />
                                <input type="number" id="lcTemperature" class="lc-num-input"
                                    min="0" max="2" step="0.05"
                                    placeholder="default"
                                    value="${a.temperature??""}" />
                            </div>
                        </div>

                        <div class="lc-gen-field">
                            <label class="lc-gen-label" for="lcTopP">
                                <span>Top-P</span>
                                <span class="lc-gen-value" id="lcTopPVal">${a.top_p??""}</span>
                            </label>
                            <div class="lc-range-row">
                                <input type="range" id="lcTopPRange" class="lc-range"
                                    min="0" max="1" step="0.01"
                                    value="${a.top_p??1}" />
                                <input type="number" id="lcTopP" class="lc-num-input"
                                    min="0" max="1" step="0.01"
                                    placeholder="default"
                                    value="${a.top_p??""}" />
                            </div>
                        </div>

                        <div class="lc-gen-field">
                            <label class="lc-gen-label" for="lcTopK">
                                <span>Top-K</span>
                                <span class="lc-gen-value" id="lcTopKVal">${a.top_k??""}</span>
                            </label>
                            <div class="lc-range-row">
                                <input type="range" id="lcTopKRange" class="lc-range"
                                    min="0" max="200" step="1"
                                    value="${a.top_k??40}" />
                                <input type="number" id="lcTopK" class="lc-num-input"
                                    min="0" max="200" step="1"
                                    placeholder="default"
                                    value="${a.top_k??""}" />
                            </div>
                        </div>

                        <div class="lc-gen-field">
                            <label class="lc-gen-label" for="lcRepPenalty">
                                <span>Repetition Penalty</span>
                                <span class="lc-gen-value" id="lcRepPenaltyVal">${a.repetition_penalty??""}</span>
                            </label>
                            <div class="lc-range-row">
                                <input type="range" id="lcRepPenaltyRange" class="lc-range"
                                    min="1" max="2" step="0.01"
                                    value="${a.repetition_penalty??1.1}" />
                                <input type="number" id="lcRepPenalty" class="lc-num-input"
                                    min="1" max="2" step="0.01"
                                    placeholder="default"
                                    value="${a.repetition_penalty??""}" />
                            </div>
                        </div>
                    </div>

                    <button class="lc-reset-btn" id="lcResetGenBtn" type="button">
                        <i data-lucide="rotate-ccw"></i> Reset to defaults
                    </button>
                </div>
            </details>

            <div id="localStatus" class="kobold-status" aria-live="polite"></div>
        </div>

        <div class="kobold-modal-footer">
            <button class="kobold-btn-secondary" id="localCancelBtn">Cancel</button>
            <button class="kobold-btn-primary" id="localConnectBtn">
                Connect Server
            </button>
        </div>
    `,document.body.appendChild(e),document.body.appendChild(n),T(n),n.addEventListener("click",o=>o.stopPropagation()),document.getElementById("localModalClose")?.addEventListener("click",L),document.getElementById("localCancelBtn")?.addEventListener("click",L),document.getElementById("localConnectBtn")?.addEventListener("click",O),n.querySelectorAll(".lc-format-chip").forEach(o=>{o.addEventListener("click",()=>{n.querySelectorAll(".lc-format-chip").forEach(i=>i.classList.remove("is-selected")),o.classList.add("is-selected");let p=o.querySelector("input[type=radio]");p&&(p.checked=!0)})}),[["lcTemperatureRange","lcTemperature","lcTemperatureVal"],["lcTopPRange","lcTopP","lcTopPVal"],["lcTopKRange","lcTopK","lcTopKVal"],["lcRepPenaltyRange","lcRepPenalty","lcRepPenaltyVal"]].forEach(([o,p,i])=>{let d=document.getElementById(o),v=document.getElementById(p),b=document.getElementById(i);!d||!v||(d.addEventListener("input",()=>{v.value=d.value,b&&(b.textContent=d.value)}),v.addEventListener("input",()=>{let S=parseFloat(v.value);isNaN(S)?b&&(b.textContent=""):(d.value=S,b&&(b.textContent=S))}))});let u=D(n,a);document.getElementById("lcResetGenBtn")?.addEventListener("click",()=>{document.getElementById("lcTemperature").value="",document.getElementById("lcTopP").value="",document.getElementById("lcTopK").value="",document.getElementById("lcRepPenalty").value="",document.getElementById("lcTemperatureRange").value=1,document.getElementById("lcTopPRange").value=1,document.getElementById("lcTopKRange").value=40,document.getElementById("lcRepPenaltyRange").value=1.1,["lcTemperatureVal","lcTopPVal","lcTopKVal","lcRepPenaltyVal"].forEach(p=>{let i=document.getElementById(p);i&&(i.textContent="")});let o=document.getElementById("localSystemPromptInput");o&&(o.value=""),typeof u=="function"&&u();try{localStorage.removeItem("multiai_compactor_model")}catch{}});let g=document.getElementById("localUrlInput");g?.focus(),g?.addEventListener("keydown",o=>{o.key==="Enter"&&O(),o.key==="Escape"&&L()}),requestAnimationFrame(()=>{e.classList.add("is-visible"),n.classList.add("is-visible")})}function D(e,l){let c=e.querySelector(".lc-compactor-picker"),a=e.querySelector("#lcCompactorTrigger"),n=e.querySelector("#lcCompactorSelect"),r=e.querySelector("#lcCompactorCurrentLabel"),u=e.querySelector("#lcCompactorClearBtn"),g=e.querySelector("#lcCompactorSearch"),o=e.querySelector("#lcCompactorOptionsList");if(!c||!a||!n||!o)return()=>{};let p=typeof document<"u"?document.getElementById("modelSelect"):null,i=[];if(p&&p.options.length>0)Array.from(p.children).forEach(t=>{if(t.tagName==="OPTGROUP"){let s=t.dataset.provider;if(s==="local"||s==="koboldcpp")return;let m=[];Array.from(t.children).forEach(y=>{y.dataset.rolling==="true"||y.value.startsWith("__rolling_connect__")||m.push({id:y.value,name:y.textContent.replace(/\s*\[Vision\]/i,"").trim()})}),m.length>0&&i.push({label:t.label.replace(/\s*\(No Key\)/i,"").trim(),models:m})}else t.tagName==="OPTION"&&!t.value.startsWith("__rolling_connect__")&&t.value!=="local"&&t.value!=="koboldcpp"&&i.push({label:"General",models:[{id:t.value,name:t.textContent}]})});else if(Array.isArray(h)&&h.length>0){let t={};h.forEach(s=>{if(!s.id||s.provider==="local"||s.provider==="koboldcpp")return;let m=s.provider||"Other";t[m]||(t[m]=[]),t[m].push({id:s.id,name:(s.name||s.id).replace(/\s*\[Vision\]/i,"").trim()})}),Object.entries(t).forEach(([s,m])=>{i.push({label:s.charAt(0).toUpperCase()+s.slice(1),models:m})})}let d=l.compactor_model||(typeof localStorage<"u"?localStorage.getItem("multiai_compactor_model"):"")||"";function v(t){if(n.value=t||"",n.dispatchEvent(new Event("change",{bubbles:!0})),!t)r.textContent="Default (Active Local Model)",r.title="Default (Active Local Model)",u&&(u.style.display="none");else{let s=t;for(let m of i){let y=m.models.find(f=>f.id===t);if(y){s=y.name;break}}r.textContent=s,r.title=`${s} (${t})`,u&&(u.style.display="inline-flex")}o.querySelectorAll(".lc-compactor-item").forEach(s=>{let m=s.dataset.value===(t||"");s.classList.toggle("is-selected",m)});try{t?localStorage.setItem("multiai_compactor_model",t):localStorage.removeItem("multiai_compactor_model")}catch{}}function b(t=""){let s=t.trim().toLowerCase();o.innerHTML="";let m=!s||"default active local model".includes(s);if(m){let f=document.createElement("div");f.className=`lc-compactor-item ${n.value?"":"is-selected"}`,f.dataset.value="",f.innerHTML=`
                <span class="lc-compactor-item-name">Default (Active Local Model)</span>
                <span class="lc-compactor-badge-tag">Local</span>
            `,f.addEventListener("click",()=>{v(""),_()}),o.appendChild(f)}let y=m?1:0;if(i.forEach(f=>{let A=f.models.filter(E=>s?E.name.toLowerCase().includes(s)||E.id.toLowerCase().includes(s)||f.label.toLowerCase().includes(s):!0);if(A.length>0){let E=document.createElement("div");E.className="lc-compactor-group-title",E.textContent=f.label,o.appendChild(E),A.forEach(k=>{let I=document.createElement("div"),K=n.value===k.id;I.className=`lc-compactor-item ${K?"is-selected":""}`,I.dataset.value=k.id,I.innerHTML=`
                        <span class="lc-compactor-item-name" title="${k.id}">${k.name}</span>
                    `,I.addEventListener("click",()=>{v(k.id),_()}),o.appendChild(I),y++})}}),y===0){let f=document.createElement("div");f.className="lc-compactor-empty",f.textContent="No models match your search",o.appendChild(f)}T(o)}function S(){c.classList.add("is-open"),a.setAttribute("aria-expanded","true"),g&&(g.value="",b(""),setTimeout(()=>g.focus(),30));let t=e.querySelector("#lcCompactorMenu");t&&requestAnimationFrame(()=>{t.scrollIntoView({block:"nearest",behavior:"smooth"})})}function _(){c.classList.remove("is-open"),a.setAttribute("aria-expanded","false")}return a.addEventListener("click",t=>{t.target.closest("#lcCompactorClearBtn")||(t.stopPropagation(),c.classList.contains("is-open")?_():S())}),a.addEventListener("keydown",t=>{(t.key==="Enter"||t.key===" "||t.key==="ArrowDown")&&(t.preventDefault(),t.stopPropagation(),S())}),u&&(u.addEventListener("click",t=>{t.stopPropagation(),v("")}),u.addEventListener("keydown",t=>{(t.key==="Enter"||t.key===" ")&&(t.preventDefault(),t.stopPropagation(),v(""))})),g?.addEventListener("input",t=>{b(t.target.value)}),g?.addEventListener("keydown",t=>{t.key==="Escape"&&(_(),a.focus())}),e.addEventListener("click",t=>{c.contains(t.target)||_()}),v(d),b(""),()=>v("")}function L(){let e=document.getElementById("localConnectModal"),l=document.getElementById("localConnectBackdrop");e&&(e.classList.remove("is-visible"),e.classList.add("is-closing")),l&&l.classList.remove("is-visible"),setTimeout(()=>{e?.remove(),l?.remove()},220)}function G(e){if(!e||typeof e!="string")return"";let l=e.trim();if(l=l.replace(/^['"]+|['"]+$/g,""),!l)return"";/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(l)||(/trycloudflare\.com|ngrok|loca\.lt|hf\.space|runpod\.net|\.app$|\.dev$|\.org$|\.io$/i.test(l)&&!/:\d+/.test(l)?l="https://"+l:l="http://"+l);try{let c=new URL(l),a=c.pathname.replace(/\/+$/,""),n=["/v1/chat/completions","/chat/completions","/v1/models","/api/v1/model","/api/v1/chat/completions","/api/v1/generate","/api/v1","/v1","/api/tags","/api/chat"];for(let r of n)if(a.endsWith(r)){a=a.slice(0,-r.length);break}return c.pathname=a,c.origin+(c.pathname==="/"?"":c.pathname)}catch{return l.replace(/\/+$/,"")}}async function O(){let e=document.getElementById("localConnectBtn"),l=document.getElementById("localUrlInput"),c=(l?.value||"").trim();if(!c){C("error","Please enter a URL."),l?.focus();return}let a=G(c);try{new URL(a)}catch{C("error","Invalid URL format. Example: http://localhost:5001 or https://your-tunnel.trycloudflare.com"),l?.focus();return}if(l&&!/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(c)){let i=/trycloudflare\.com|ngrok|loca\.lt|hf\.space|runpod\.net|\.app$|\.dev$|\.org$|\.io$/i.test(c)&&!/:\d+/.test(c)?"https://":"http://";l.value=i+c}let n=document.querySelector("input[name='localApiFormat']:checked")?.value||"kobold",r=i=>{let d=document.getElementById(i),v=d?parseFloat(d.value):NaN;return isNaN(v)||d.value===""?null:v},u=document.getElementById("localSystemPromptInput"),o=document.getElementById("lcCompactorSelect")?.value?.trim()||null,p={temperature:r("lcTemperature"),top_p:r("lcTopP"),top_k:r("lcTopK")!==null?Math.round(r("lcTopK")):null,repetition_penalty:r("lcRepPenalty"),system_prompt:u?.value?.trim()||null,compactor_model:o};e&&(e.disabled=!0,e.innerHTML='<span class="kobold-spinner"></span> Connecting\u2026'),C("loading","Reaching server\u2026");try{let i=await fetch("/api/local/probe",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({base_url:a,api_format:n,...p}),signal:AbortSignal.timeout(1e4)}),d=await i.json();if(!i.ok||!d.success){C("error",d.error||`Server error (${i.status})`),e&&(e.disabled=!1,e.innerHTML="Connect Server");return}j(d.base_url,n,p);try{o?localStorage.setItem("multiai_compactor_model",o):localStorage.removeItem("multiai_compactor_model")}catch{}C("success",`Connected \u2014 ${d.model_name} (${d.context_size?.toLocaleString()??"?"} ctx)`),R(d),typeof P=="function"&&P(d),setTimeout(L,1100)}catch(i){let d=i.name==="TimeoutError"?"Timed out \u2014 is the server running at that URL?":i.message||"Connection failed";C("error",d),e&&(e.disabled=!1,e.innerHTML="Connect Server")}}function C(e,l){let c=document.getElementById("localStatus");if(!c)return;c.className=`kobold-status kobold-status--${e}`;let a={error:"alert-circle",success:"check-circle",loading:"loader"};c.innerHTML=`<i data-lucide="${a[e]||"info"}"></i><span>${l}</span>`,T(c)}function te(e){R(e)}function R(e){let l=document.getElementById("modelSelect");if(!l)return;let c=e.model_id,a=`${e.model_name} [Local]`;["local","koboldcpp"].forEach(o=>{l.querySelectorAll(`option[data-provider='${o}']`).forEach(p=>p.remove()),l.querySelectorAll(`optgroup[data-provider='${o}']`).forEach(p=>p.remove())});let n=l.querySelector("optgroup[data-provider='local']");n?n.innerHTML="":(n=document.createElement("optgroup"),n.label="Local",n.dataset.provider="local",l.appendChild(n));let r=document.createElement("option");r.value=c,r.textContent=a,r.dataset.provider="local",r.dataset.vision="false",n.appendChild(r);let u=h.findIndex(o=>o.provider==="local"||o.provider==="koboldcpp"),g={id:c,name:a,provider:"local",supports_tools:e.supports_tools!==!1,supports_vision:!1,max_context_tokens:e.context_size||4096};u>=0?h[u]=g:h.push(g),w[c]="local",l.value=c,l.dispatchEvent(new Event("change",{bubbles:!0}))}export{te as _injectKoboldModel,R as _injectLocalModel,F as clearKoboldSession,Z as clearLocalSession,U as getKoboldSessionUrl,V as getLocalSessionUrl,G as normalizeServerUrl,X as openKoboldConnectModal,ee as openLocalConnectModal,Q as showKoboldConnectModal,$ as showLocalConnectModal,Y as tryKoboldAutoReconnect,H as tryLocalAutoReconnect};
//# sourceMappingURL=local-connect-ZJZLSMK4.js.map
