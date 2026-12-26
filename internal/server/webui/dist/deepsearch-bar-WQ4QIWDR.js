import{D as y}from"./chunk-GIZ7Z4RW.js";import"./chunk-CU2MCJJW.js";import"./chunk-EZ6AYRXA.js";import"./chunk-3Z7D6QGJ.js";import"./chunk-3QKMK4EA.js";import{a as p}from"./chunk-Y7DUMVF3.js";function C(e){let s=Math.min(100,Math.max(0,e.progress||0)),i=e.status==="completed",l=e.status==="failed";return`
    <div class="deepsearch-stats-box ${i?"is-completed":""} ${l?"is-failed":""}" id="deepsearch-box-${e.id}" data-job-id="${e.id}">
        <!-- Header Row -->
        <div class="ds-box-header">
            <div class="ds-box-title-wrap">
                <span class="ds-pulse-dot ${i?"pulse-green":l?"pulse-red":"pulse-amber"}"></span>
                <span class="ds-badge">DEEPSEARCH</span>
                <span class="ds-phase-tag" id="ds-phase-${e.id}">${e.phase||"Starting Research"}</span>
            </div>
            <div class="ds-pct-badge" id="ds-pct-${e.id}">${s}%</div>
        </div>

        <!-- Animated Progress Bar -->
        <div class="ds-progress-track">
            <div class="ds-progress-fill" id="ds-fill-${e.id}" style="width: ${s}%;">
                <div class="ds-progress-glow"></div>
            </div>
        </div>

        <!-- Live Status Subtext -->
        <div class="ds-status-text" id="ds-status-${e.id}">
            ${e.statusText||"Initializing multi-agent research graph..."}
        </div>

        <!-- Micro-stats Row -->
        <div class="ds-stats-row">
            <div class="ds-stat-pill" title="Candidate web sources identified">
                <i data-lucide="compass" class="ds-stat-icon"></i>
                <span id="ds-stat-sources-${e.id}">${e.stats?.sourcesFound||0} Sources</span>
            </div>
            <div class="ds-stat-pill" title="Pages scraped and analyzed">
                <i data-lucide="file-check" class="ds-stat-icon"></i>
                <span id="ds-stat-dug-${e.id}">${e.stats?.sourcesDug||0} Analyzed</span>
            </div>
            <div class="ds-stat-pill" title="Parallel autonomous agents">
                <i data-lucide="users" class="ds-stat-icon"></i>
                <span id="ds-stat-agents-${e.id}">4 Subagents</span>
            </div>
            
            <button type="button" class="ds-logs-toggle" id="ds-logs-btn-${e.id}" aria-label="Toggle activity log">
                <span class="ds-logs-toggle-text">Logs</span>
                <i data-lucide="chevron-down" class="ds-toggle-chevron"></i>
            </button>
        </div>

        <!-- Collapsible Activity Drawer -->
        <div class="ds-activity-drawer" id="ds-drawer-${e.id}" style="display: none;">
            <div class="ds-logs-container" id="ds-logs-${e.id}">
                ${(e.logs||[]).slice(-8).map(a=>`<div class="ds-log-item"><span class="ds-log-time">${new Date(a.timestamp||Date.now()).toLocaleTimeString([],{hour:"2-digit",minute:"2-digit",second:"2-digit"})}</span> ${$(a.text)}</div>`).join("")}
            </div>
        </div>

        <!-- Completion Report Action -->
        <div class="ds-completion-row" id="ds-complete-${e.id}" style="${i?"display: flex;":"display: none;"}">
            <div class="ds-complete-msg">
                <i data-lucide="check-circle-2" class="ds-complete-icon"></i>
                <span>Deep research completed and verified.</span>
            </div>
            <button type="button" class="ds-view-report-btn" id="ds-view-btn-${e.id}">
                <i data-lucide="file-text" class="ds-btn-icon"></i>
                <span>Open Final Report</span>
            </button>
        </div>
    </div>
    `}function $(e){return e?String(e).replace(/[&<>"']/g,s=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"})[s]):""}function h(e,s){if(!e||!s)return;let i=e.querySelector(`#ds-logs-btn-${s}`),l=e.querySelector(`#ds-drawer-${s}`);i&&l&&!i._wired&&(i._wired=!0,i.addEventListener("click",()=>{let t=l.style.display==="none";l.style.display=t?"block":"none",i.classList.toggle("is-open",t),p(i)}));let a=e.querySelector(`#ds-view-btn-${s}`);a&&!a._wired&&(a._wired=!0,a.addEventListener("click",async()=>{let t=e.querySelector(`#ds-report-view-${s}`);if(t||(t=document.createElement("div"),t.id=`ds-report-view-${s}`,t.className="ds-report-view-container",t.style.display="none",e.appendChild(t)),t.style.display==="block"){t.style.display="none";let d=a.querySelector("span");d&&(d.textContent="Open Final Report");return}let r=a.querySelector("span");r&&(r.textContent="Loading Report...");try{let c=(await(await fetch(`/api/deepsearch/status/${encodeURIComponent(s)}`)).json()).job?.finalReport||"Report ready in artifacts directory.",{parseMarkdown:o}=await import("./renderer-J7ZUPQPA.js");t.innerHTML=`<div class="ds-report-content markdown-body">${o(c)}</div>`,t.style.display="block",r&&(r.textContent="Hide Final Report");let n=document.getElementById("chat");n&&y(n)}catch{r&&(r.textContent="Failed to load report")}}))}function q(e,s,i){if(!e||!s)return;let l=!1;h(s,e);let a=setInterval(async()=>{if(l){clearInterval(a);return}try{let t=await fetch(`/api/deepsearch/status/${encodeURIComponent(e)}`);if(!t.ok)return;let d=(await t.json()).job;if(!d)return;w(s,d),(d.status==="completed"||d.status==="failed")&&(l=!0,clearInterval(a),typeof i=="function"&&i(d))}catch(t){console.warn("[DeepSearch Poller Error]",t)}},1200);return p(s),a}function w(e,s){let i=e.querySelector(`#deepsearch-box-${s.id}`);if(!i)return;let l=Math.min(100,Math.max(0,s.progress||0)),a=s.status==="completed",t=s.status==="failed";a?(i.classList.add("is-completed"),i.classList.remove("is-failed")):t&&(i.classList.add("is-failed"),i.classList.remove("is-completed"));let r=e.querySelector(`#ds-pct-${s.id}`);r&&(r.textContent=`${l}%`);let d=e.querySelector(`#ds-fill-${s.id}`);d&&(d.style.width=`${l}%`);let u=e.querySelector(`#ds-phase-${s.id}`);u&&(u.textContent=s.phase||"Searching");let c=e.querySelector(`#ds-status-${s.id}`);c&&(c.textContent=s.statusText||"");let o=e.querySelector(`#ds-stat-sources-${s.id}`);o&&(o.textContent=`${s.stats?.sourcesFound||0} Sources`);let n=e.querySelector(`#ds-stat-dug-${s.id}`);n&&(n.textContent=`${s.stats?.sourcesDug||0} Analyzed`);let v=i.querySelector(".ds-pulse-dot");v&&(v.className=`ds-pulse-dot ${a?"pulse-green":t?"pulse-red":"pulse-amber"}`);let f=e.querySelector(`#ds-logs-${s.id}`);f&&Array.isArray(s.logs)&&(f.innerHTML=s.logs.slice(-10).map(m=>`<div class="ds-log-item"><span class="ds-log-time">${new Date(m.timestamp||Date.now()).toLocaleTimeString([],{hour:"2-digit",minute:"2-digit",second:"2-digit"})}</span> ${$(m.text)}</div>`).join(""));let g=e.querySelector(`#ds-complete-${s.id}`);g&&(g.style.display=a?"flex":"none",p(g))}export{C as renderDeepSearchBar,q as startDeepSearchPolling,w as updateDeepSearchBarDOM,h as wireDeepSearchBar};
//# sourceMappingURL=deepsearch-bar-WQ4QIWDR.js.map
