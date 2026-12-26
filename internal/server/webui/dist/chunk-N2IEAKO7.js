import{a as v,b as w}from"./chunk-EZ6AYRXA.js";import{a as p}from"./chunk-3QKMK4EA.js";var l=!1,o=null,a=null,i=null,$=null;function x(t){if(!t)return"";let e=t.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)$/);if(!e)return t;let n=parseInt(e[1],10).toString(16).padStart(2,"0"),s=parseInt(e[2],10).toString(16).padStart(2,"0"),r=parseInt(e[3],10).toString(16).padStart(2,"0");if(e[4]!==void 0&&parseFloat(e[4])<1){let c=Math.round(parseFloat(e[4])*255).toString(16).padStart(2,"0");return`#${n}${s}${r}${c}`.toUpperCase()}return`#${n}${s}${r}`.toUpperCase()}function I(t){if(!t||t===document.body||t===document.documentElement)return"body";if(t.id)return`#${t.id}`;let e=t.tagName.toLowerCase(),n=Array.from(t.classList||[]).filter(s=>!s.startsWith("element-inspector")&&!s.startsWith("is-")).slice(0,2);if(n.length>0)return`${e}.${n.join(".")}`;if(t.parentElement){let s=I(t.parentElement),r=Array.from(t.parentElement.children).filter(c=>c.tagName===t.tagName);if(r.length>1){let c=r.indexOf(t)+1;return`${s} > ${e}:nth-of-type(${c})`}return`${s} > ${e}`}return e}function C(t){let e=t.getBoundingClientRect(),n=window.getComputedStyle(t),s=I(t),r=t.getAttribute("aria-label")||t.getAttribute("title")||t.getAttribute("alt")||t.getAttribute("placeholder")||(t.innerText?t.innerText.trim().slice(0,48):""),c=t.getAttribute("role")||t.tagName.toLowerCase(),y=t.tabIndex>=0||["a","button","input","textarea","select"].includes(t.tagName.toLowerCase()),h=t.tagName.toLowerCase(),g=Array.from(t.classList||[]).filter(d=>!d.startsWith("element-inspector")&&!d.startsWith("is-")).slice(0,2).map(d=>"."+d).join(""),b=`${h}${g}`,f=`${e.width.toFixed(1)} \xD7 ${e.height.toFixed(1)}`;return{selector:s,tagName:t.tagName,tagDisplay:b,dimsDisplay:f,id:t.id||"",classList:Array.from(t.classList||[]),rect:{x:Math.round(e.x),y:Math.round(e.y),width:parseFloat(e.width.toFixed(2)),height:parseFloat(e.height.toFixed(2))},styles:{color:x(n.color),backgroundColor:x(n.backgroundColor),font:`${n.fontSize} ${n.fontFamily.split(",")[0].replace(/['"]/g,"")}`,padding:`${n.paddingTop} ${n.paddingRight} ${n.paddingBottom} ${n.paddingLeft}`.replace(/px/g,"px "),margin:`${n.marginTop} ${n.marginRight} ${n.marginBottom} ${n.marginLeft}`.replace(/px/g,"px ")},accessibility:{name:r,role:c,focusable:y},outerHTML:(t.outerHTML||"").slice(0,1500)}}function _(){return l}function B(){typeof document>"u"||(o||(o=document.createElement("div"),o.id="elementInspectorOverlay",o.className="element-inspector-overlay",document.body.appendChild(o)),a||(a=document.createElement("div"),a.id="elementInspectorTooltip",a.className="element-inspector-tooltip",document.body.appendChild(a)),i||(i=document.createElement("div"),i.id="elementInspectorBar",i.className="element-inspector-bar",i.style.display="none",i.innerHTML=`
            <span>Selecting element...</span>
            <button type="button" class="inspector-cancel-btn" id="elementInspectorCancelBtn">Cancel</button>
        `,document.body.appendChild(i),i.querySelector("#elementInspectorCancelBtn")?.addEventListener("click",()=>{u()})),window.addEventListener("message",t=>{if(t.data)if(t.data.type==="MULTIAI_ELEMENT_SELECTED"&&t.data.elementData){u();let e=t.data.elementData,n=v(e.selector,e.tagName);w({type:"element",id:e.selector,label:n,data:e})}else if(t.data.type==="MULTIAI_ELEMENT_HOVER"&&t.data.elementData){if(!l)return;let e=document.getElementById("rightPanelBrowserFrame");if(!e)return;let n=e.getBoundingClientRect(),s=t.data.rect||t.data.elementData?.rect;if(!s)return;let r={top:n.top+s.top,left:n.left+s.left,width:s.width,height:s.height,bottom:n.top+s.top+s.height,right:n.left+s.left+s.width};F(t.data.elementData,r)}else t.data.type==="MULTIAI_ELEMENT_UNHOVER"&&(o&&(o.style.display="none"),a&&(a.style.display="none"))}),window.addEventListener("keydown",t=>{l&&t.key==="Escape"&&u()},!0))}function T(t){if(!l)return;let e=document.elementFromPoint(t.clientX,t.clientY);if(!e||e===o||e===a||e===i||i?.contains(e)||e.tagName==="IFRAME"||e.id==="rightPanelBrowserFrame")return;$=e;let n=e.getBoundingClientRect(),s=C(e);F(s,n)}function F(t,e){if(!o||!a)return;let n=t.tagDisplay||(t.tagName?t.tagName.toLowerCase():"element"),s=t.dimsDisplay||`${e.width.toFixed(1)} \xD7 ${e.height.toFixed(1)}`,r=t.styles?.rawColor||t.styles?.color||"#ffffff",c=t.styles?.color||"#FFFFFF",y=t.styles?.rawBg||t.styles?.backgroundColor||"transparent",h=t.styles?.backgroundColor||"transparent",g=t.styles?.font||"inherit",b=t.styles?.padding||"0px",f=t.accessibility?.name||"",d=t.accessibility?.role||n.split(".")[0],L=!!t.accessibility?.focusable;o.style.display="block",o.style.top=`${e.top}px`,o.style.left=`${e.left}px`,o.style.width=`${e.width}px`,o.style.height=`${e.height}px`,a.innerHTML=`
        <div class="inspector-tt-header">
            <span class="inspector-tt-tag">${p(n)}</span>
            <span class="inspector-tt-dims">${s}</span>
        </div>
        <div class="inspector-tt-specs">
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Color</span>
                <span class="inspector-tt-val">
                    <span class="inspector-swatch" style="background:${r};"></span>
                    ${c}
                </span>
            </div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Font</span>
                <span class="inspector-tt-val" title="${p(g)}">${p(g)}</span>
            </div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Background</span>
                <span class="inspector-tt-val">
                    <span class="inspector-swatch" style="background:${y};"></span>
                    ${h}
                </span>
            </div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Padding</span>
                <span class="inspector-tt-val">${b}</span>
            </div>
        </div>
        <div class="inspector-tt-a11y">
            <div class="inspector-tt-a11y-hdr">ACCESSIBILITY</div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Name</span>
                <span class="inspector-tt-val" title="${p(f)}">${p(f||"\u2014")}</span>
            </div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Role</span>
                <span class="inspector-tt-val">${p(d)}</span>
            </div>
            <div class="inspector-tt-row">
                <span class="inspector-tt-lbl">Keyboard-focusable</span>
                <span class="inspector-tt-val ${L?"a11y-yes":"a11y-no"}">${L?"\u2713":"\u2014"}</span>
            </div>
        </div>
    `,a.style.display="block";let E=a.getBoundingClientRect(),m=e.top-E.height-8;m<10&&(m=e.bottom+8),m=Math.max(10,Math.min(window.innerHeight-E.height-10,m));let N=Math.max(10,Math.min(window.innerWidth-E.width-10,e.left));a.style.top=`${m}px`,a.style.left=`${N}px`}function M(t){if(!l||i&&i.contains(t.target))return;t.preventDefault(),t.stopPropagation();let e=$||document.elementFromPoint(t.clientX,t.clientY);if(!e)return;let n=C(e);u();let s=v(n.selector,n.tagName);w({type:"element",id:n.selector,label:s,data:n})}function S(){if(B(),l)return;l=!0,document.body.classList.add("is-element-inspecting"),i&&(i.style.display="flex"),window.addEventListener("mousemove",T,!0),window.addEventListener("click",M,!0);let t=document.getElementById("rightPanelBrowserFrame");if(t&&t.contentWindow)try{t.contentWindow.postMessage({type:"MULTIAI_TOGGLE_ELEMENT_INSPECTOR",active:!0},"*")}catch{}}function u(){if(!l)return;l=!1,document.body.classList.remove("is-element-inspecting"),o&&(o.style.display="none"),a&&(a.style.display="none"),i&&(i.style.display="none"),$=null,window.removeEventListener("mousemove",T,!0),window.removeEventListener("click",M,!0);let t=document.getElementById("rightPanelBrowserFrame");if(t&&t.contentWindow)try{t.contentWindow.postMessage({type:"MULTIAI_TOGGLE_ELEMENT_INSPECTOR",active:!1},"*")}catch{}}function H(){l?u():S()}export{_ as a,B as b,S as c,u as d,H as e};
//# sourceMappingURL=chunk-N2IEAKO7.js.map
