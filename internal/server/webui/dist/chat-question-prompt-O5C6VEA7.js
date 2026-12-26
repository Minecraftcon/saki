import{a as w}from"./chunk-3QKMK4EA.js";import{a as C}from"./chunk-Y7DUMVF3.js";var k=null;function Q(l){if(!l)return[];let u=[];return Array.isArray(l)?u=l:Array.isArray(l.questions)?u=l.questions:l.question&&(u=[l]),u.map((e,f)=>{let t=[];return Array.isArray(e.options)?t=e.options:typeof e.options=="string"&&(t=e.options.split(`
`).map(m=>m.trim()).filter(Boolean)),{id:e.id||`q_${f}`,question:e.question||e.title||`Question ${f+1}`,options:t,is_multi_select:!!(e.is_multi_select||e.multiSelect||e.isMultiSelect),allow_custom:e.allow_custom!==!1&&e.allowCustom!==!1}}).filter(e=>e.question&&(e.options.length>0||e.allow_custom))}function T(l="dismissed"){k&&(k.resolve({status:"cancelled",reason:l}),k.cleanup())}function O(l){k&&T("Replaced by new question prompt");let u=Q(l);if(u.length===0)return Promise.resolve({status:"skipped",reason:"No questions provided"});let e=document.getElementById("chatboxDock");return e?new Promise(f=>{let t=0,m=u.length,v={},g={},r={};for(let s=0;s<m;s++)v[s]=new Set,g[s]="",r[s]=!1;let i=document.createElement("div");i.className="question-prompt-card";let h=()=>{document.removeEventListener("keydown",_),i.classList.add("closing"),setTimeout(()=>{i.parentNode&&i.remove()},180),k=null};k={resolve:f,cleanup:h};let y=()=>{let s=u[t],o=v[t],a=s.is_multi_select,p=r[t],c=m>1?`
                <div class="question-pagination">
                    <button type="button" class="question-page-btn prev-page-btn" ${t===0?"disabled":""} title="Previous question" aria-label="Previous question">
                        <i data-lucide="chevron-left"></i>
                    </button>
                    <span class="question-page-indicator">${t+1}/${m}</span>
                    <button type="button" class="question-page-btn next-page-btn" ${t===m-1?"disabled":""} title="Next question" aria-label="Next question">
                        <i data-lucide="chevron-right"></i>
                    </button>
                </div>
            `:"",q="";s.options.forEach((n,d)=>{let H=o.has(n);q+=`
                    <div class="question-option-item ${H?"selected":""} ${a?"is-multi":""}" data-opt="${w(n)}">
                        <span class="question-opt-indicator"></span>
                        <span class="question-opt-num">${d+1}</span>
                        <span class="question-opt-label">${w(n)}</span>
                    </div>
                `});let $="";if(s.allow_custom){let n=g[t]||"";$=`
                    <div class="question-option-item question-custom-option ${p?"selected":""} ${a?"is-multi":""}">
                        <span class="question-opt-indicator"></span>
                        <span class="question-opt-num">${s.options.length+1}</span>
                        <div class="question-custom-box">
                            <span class="question-opt-label">Write your own answer</span>
                            <input type="text" class="question-custom-input" placeholder="Type custom response\u2026" value="${w(n)}" ${p?"":'style="display:none;"'}>
                        </div>
                    </div>
                `}let S=t===m-1,b=S?"Submit":"Next",E=S?"check":"arrow-right";i.innerHTML=`
                <div class="question-header">
                    <div class="question-title-wrap">
                        <div class="question-icon-badge">
                            <i data-lucide="help-circle"></i>
                        </div>
                        <span class="question-title">${w(s.question)}</span>
                    </div>
                    ${c}
                </div>

                <div class="question-options-list">
                    ${q}
                    ${$}
                </div>

                <div class="question-actions-bar">
                    <button type="button" class="question-skip-btn" title="Skip questions">Skip</button>
                    <button type="button" class="question-submit-btn" title="${b}">
                        <span>${b}</span>
                        <i data-lucide="${E}"></i>
                    </button>
                </div>
            `,C(i);let N=i.querySelector(".prev-page-btn");N&&N.addEventListener("click",()=>{t>0&&(t--,y())});let A=i.querySelector(".next-page-btn");A&&A.addEventListener("click",()=>{t<m-1&&(t++,y())}),i.querySelectorAll(".question-option-item:not(.question-custom-option)").forEach(n=>{n.addEventListener("click",()=>{let d=n.dataset.opt;a?o.has(d)?o.delete(d):o.add(d):(o.clear(),o.add(d),r[t]=!1),y()})});let I=i.querySelector(".question-custom-option"),L=i.querySelector(".question-custom-input");I&&L&&(I.addEventListener("click",n=>{if(n.target===L)return;a?r[t]=!r[t]:(o.clear(),r[t]=!0),y();let d=i.querySelector(".question-custom-input");d&&r[t]&&(d.style.display="block",d.focus())}),L.addEventListener("input",n=>{g[t]=n.target.value,r[t]=!0}),L.addEventListener("keydown",n=>{n.key==="Enter"&&(n.preventDefault(),n.stopPropagation(),x())}));let P=i.querySelector(".question-skip-btn");P&&P.addEventListener("click",()=>{h(),f({status:"skipped",reason:"User skipped answering"})});let B=i.querySelector(".question-submit-btn");B&&B.addEventListener("click",x)},x=()=>{if(t<m-1){t++,y();return}let s=u.map((o,a)=>{let p=Array.from(v[a]),c=r[a]&&g[a]?.trim()?g[a].trim():"",q=p.map(b=>{let E=o.options.indexOf(b);return E>=0&&!/^option\s+\d+/i.test(b)&&!/^\d+[\.\)]\s*/.test(b)?`Option ${E+1}: ${b}`:b});c&&q.push(c);let $=[...p];c&&$.push(c);let S=q.length===1?q[0]:q.length>1?q.join(", "):c||"No preference";return{question:o.question,answer:S,rawSelections:$}});h(),f({status:"answered",answers:s})},_=s=>{let o=document.activeElement?document.activeElement.tagName.toLowerCase():"";if(o==="input"||o==="textarea"){s.key==="Escape"&&(h(),f({status:"skipped",reason:"User cancelled"}));return}let a=u[t],p=parseInt(s.key,10);if(!isNaN(p)&&p>=1&&p<=a.options.length){s.preventDefault();let c=a.options[p-1];a.is_multi_select?v[t].has(c)?v[t].delete(c):v[t].add(c):(v[t].clear(),v[t].add(c),r[t]=!1),y()}else s.key==="Escape"&&(h(),f({status:"skipped",reason:"User cancelled"}))};document.addEventListener("keydown",_),e.insertBefore(i,e.firstChild),y()}):Promise.resolve({status:"skipped",reason:"Composer dock not found"})}export{T as dismissQuestionPrompt,Q as normalizeQuestionsPayload,O as promptUserQuestions};
//# sourceMappingURL=chat-question-prompt-O5C6VEA7.js.map
