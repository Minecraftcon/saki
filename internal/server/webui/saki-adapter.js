// Saki API Adapter: translates MultiAI's /api/* frontend calls to saki's /v1/* backend.
(function () {
    const origFetch = window.fetch.bind(window);
    let activeSessionId = localStorage.getItem("saki_session_id") || ("web-" + Date.now());
    localStorage.setItem("saki_session_id", activeSessionId);

    function showHILPrompt(id, filePath, preview) {
        if (!id || typeof document === "undefined") return;
        const overlay = document.createElement("div");
        overlay.style.cssText = "position:fixed;inset:0;z-index:99999;background:rgba(0,0,0,0.65);display:flex;align-items:center;justify-content:center;padding:16px;";
        const card = document.createElement("div");
        card.style.cssText = "background:#161618;color:#f2f2f2;border:1px solid rgba(255,255,255,0.14);border-radius:12px;max-width:540px;width:100%;padding:18px;font-family:var(--font-sans,system-ui,sans-serif);";
        const title = document.createElement("div");
        title.style.cssText = "font-weight:600;font-size:15px;margin-bottom:8px;";
        title.textContent = "Outside workspace write";
        const pathEl = document.createElement("div");
        pathEl.style.cssText = "font-family:var(--font-mono,monospace);font-size:12px;color:#b8b8c0;word-break:break-all;margin-bottom:10px;";
        pathEl.textContent = filePath;
        const pre = document.createElement("pre");
        if (preview) {
            pre.style.cssText = "background:#0e0e11;border:1px solid rgba(255,255,255,0.08);border-radius:8px;padding:10px;font-family:var(--font-mono,monospace);font-size:12px;max-height:220px;overflow:auto;margin:0 0 14px;white-space:pre-wrap;color:#d6d6dc;";
            pre.textContent = preview;
        }
        const btns = document.createElement("div");
        btns.style.cssText = "display:flex;flex-wrap:wrap;gap:8px;justify-content:flex-end;";
        const opts = [
            ["Yes", "allow_once"],
            ["No", "deny_once"],
            ["Always allow dir", "allow_always"],
            ["Always deny dir", "deny_always"]
        ];
        const submit = (decision) => {
            overlay.remove();
            origFetch("/v1/hil/" + encodeURIComponent(id), {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ decision })
            }).catch(() => {});
        };
        opts.forEach(([label, dec]) => {
            const b = document.createElement("button");
            b.type = "button";
            b.textContent = label;
            b.style.cssText = "padding:6px 12px;border-radius:6px;border:1px solid rgba(255,255,255,0.16);background:" + (dec === "allow_once" ? "#2c2c2e" : "#1a1a1c") + ";color:#f2f2f2;cursor:pointer;font-size:13px;";
            b.onclick = () => submit(dec);
            btns.appendChild(b);
        });
        card.appendChild(title);
        card.appendChild(pathEl);
        if (preview) card.appendChild(pre);
        card.appendChild(btns);
        overlay.appendChild(card);
        document.body.appendChild(overlay);
    }

    function jsonRes(obj, status = 200) {
        return new Response(JSON.stringify(obj), {
            status,
            headers: { "Content-Type": "application/json" }
        });
    }

    async function handleModels() {
        const [mRes, pRes] = await Promise.all([
            origFetch("/v1/models"),
            origFetch("/v1/providers").catch(() => null)
        ]);
        const mData = mRes.ok ? await mRes.json() : {};
        const pData = pRes && pRes.ok ? await pRes.json() : {};
        const byProv = mData.models || {};
        const activeProv = mData.active || pData.active || "";
        const activeModel = mData.model || "";
        const providers = Object.keys(byProv).map(pid => ({
            id: pid,
            name: pid,
            default: pid === activeProv,
            models: (byProv[pid] || []).map(id => ({
                id,
                name: id,
                default: pid === activeProv && id === activeModel
            }))
        }));
        return jsonRes({ providers, active: activeProv, model: activeModel });
    }

    async function handleChatsList() {
        const res = await origFetch("/v1/sessions");
        if (!res.ok) return jsonRes({ chats: [] });
        const data = await res.json();
        const chats = (data.sessions || []).map(s => ({
            id: s.id,
            title: s.name || s.id,
            updatedAt: s.updated_at ? new Date(s.updated_at).getTime() : Date.now(),
            createdAt: s.created_at ? new Date(s.created_at).getTime() : Date.now(),
            messageCount: (s.messages || []).length
        }));
        return jsonRes({ chats });
    }

    async function handleChatGet(id) {
        const res = await origFetch("/v1/sessions/" + encodeURIComponent(id));
        if (!res.ok) return jsonRes({ error: "not found" }, res.status);
        const data = await res.json();
        const s = data.session || data;
        activeSessionId = s.id || id;
        localStorage.setItem("saki_session_id", activeSessionId);
        return jsonRes({
            id: s.id,
            title: s.name || s.id,
            messages: (s.messages || []).filter(m => m.role !== "system"),
            updatedAt: s.updated_at ? new Date(s.updated_at).getTime() : Date.now()
        });
    }

    async function handleChatPost(init) {
        let body = {};
        try { body = JSON.parse(init?.body || "{}"); } catch (_) {}
        const msgs = Array.isArray(body.messages) ? body.messages : [];
        let lastUser = "";
        for (let i = msgs.length - 1; i >= 0; i--) {
            if (msgs[i].role === "user") {
                const c = msgs[i].content;
                lastUser = typeof c === "string" ? c : (Array.isArray(c) ? c.filter(p => p.type === "text").map(p => p.text).join("\n") : "");
                break;
            }
        }
        if (body.model) {
            await origFetch("/v1/models", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ model: body.model, provider: body.provider || "" })
            }).catch(() => {});
        }
        const sakiRes = await origFetch("/v1/chat", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                session_id: activeSessionId,
                message: lastUser,
                stream: true
            }),
            signal: init?.signal
        });
        if (!sakiRes.ok || !sakiRes.body) return sakiRes;

        const reader = sakiRes.body.getReader();
        const decoder = new TextDecoder();
        const encoder = new TextEncoder();
        let buf = "";

        const stream = new ReadableStream({
            async pull(controller) {
                while (true) {
                    const { value, done } = await reader.read();
                    if (done) {
                        controller.enqueue(encoder.encode("data: [DONE]\n\n"));
                        controller.close();
                        return;
                    }
                    buf += decoder.decode(value, { stream: true });
                    const parts = buf.split("\n\n");
                    buf = parts.pop() || "";
                    for (const part of parts) {
                        const line = part.split("\n").find(l => l.startsWith("data:"));
                        if (!line) continue;
                        const raw = line.slice(5).trim();
                        if (!raw || raw === "[DONE]") continue;
                        try {
                            const ev = JSON.parse(raw);
                            if (ev.type === "assistant_delta" && ev.content) {
                                const chunk = { choices: [{ delta: { content: ev.content } }] };
                                controller.enqueue(encoder.encode("data: " + JSON.stringify(chunk) + "\n\n"));
                            } else if (ev.type === "reasoning_delta" && ev.content) {
                                const chunk = { choices: [{ delta: { reasoning_content: ev.content } }] };
                                controller.enqueue(encoder.encode("data: " + JSON.stringify(chunk) + "\n\n"));
                            } else if (ev.type === "tool_call") {
                                const name = ev.tool_name || (ev.tool_call && ev.tool_call.name) || "tool";
                                const rawArgs = ev.tool_call && ev.tool_call.arguments ? (typeof ev.tool_call.arguments === "string" ? ev.tool_call.arguments : JSON.stringify(ev.tool_call.arguments)) : "";
                                const brief = rawArgs.length > 120 ? rawArgs.slice(0, 120) + "…" : rawArgs;
                                const line = `\n\n> **${name}** ${brief ? "`" + brief + "`" : ""}\n`;
                                const chunk = { choices: [{ delta: { content: line } }] };
                                controller.enqueue(encoder.encode("data: " + JSON.stringify(chunk) + "\n\n"));
                            } else if (ev.type === "tool_result") {
                                const name = ev.tool_name || "tool";
                                const resLen = (ev.tool_result || "").length;
                                const line = `> ✓ ${name} (${resLen} chars)\n\n`;
                                const chunk = { choices: [{ delta: { content: line } }] };
                                controller.enqueue(encoder.encode("data: " + JSON.stringify(chunk) + "\n\n"));
                            } else if (ev.type === "hil_request") {
                                showHILPrompt(ev.tool_name, ev.content || "", ev.tool_result || "");
                            } else if (ev.type === "error" && ev.error) {
                                const chunk = { choices: [{ delta: { content: "\n\n**Error:** " + ev.error + "\n" } }] };
                                controller.enqueue(encoder.encode("data: " + JSON.stringify(chunk) + "\n\n"));
                            } else if (ev.type === "done") {
                                controller.enqueue(encoder.encode("data: [DONE]\n\n"));
                            }
                        } catch (_) {}
                    }
                    return;
                }
            },
            cancel() { try { reader.cancel(); } catch (_) {} }
        });

        return new Response(stream, {
            status: 200,
            headers: { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" }
        });
    }

    window.fetch = async function (input, init) {
        const url = typeof input === "string" ? input : (input && input.url) || "";
        const path = url.replace(/^https?:\/\/[^/]+/, "");
        const method = ((init && init.method) || "GET").toUpperCase();

        if (!path.startsWith("/api/")) {
            return origFetch(input, init);
        }
        if (path === "/api/models") return handleModels();
        if (path === "/api/chat" && method === "POST") return handleChatPost(init);
        if (path === "/api/chats" && method === "GET") return handleChatsList();
        if (path === "/api/chats/session") {
            if (method === "POST") {
                try {
                    const b = JSON.parse(init?.body || "{}");
                    if (b.chatId) {
                        activeSessionId = b.chatId;
                        localStorage.setItem("saki_session_id", activeSessionId);
                    }
                } catch (_) {}
            }
            return jsonRes({ ok: true, chatId: activeSessionId });
        }
        if (path === "/api/chats/save" || path === "/api/chats/append") {
            return jsonRes({ ok: true, id: activeSessionId });
        }
        if (path.startsWith("/api/chats/")) {
            const id = decodeURIComponent(path.slice("/api/chats/".length));
            if (method === "DELETE") {
                await origFetch("/v1/sessions/" + encodeURIComponent(id), { method: "DELETE" });
                return jsonRes({ ok: true });
            }
            return handleChatGet(id);
        }
        if (path === "/api/system-info") {
            const h = await origFetch("/health").then(r => r.json()).catch(() => ({}));
            return jsonRes({ ok: true, agent: h.agent || "saki", status: h.status || "ok" });
        }
        if (path.startsWith("/api/file") || path.startsWith("/api/files")) {
            const u = new URL(url, window.location.origin);
            const q = u.searchParams.get("q") || "";
            return origFetch("/v1/files?q=" + encodeURIComponent(q));
        }
        if (path === "/api/pty/spawn" && method === "POST") {
            const r = await origFetch("/v1/pty", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: init?.body || "{}"
            });
            const d = await r.json().catch(() => ({}));
            return jsonRes({ pty_id: d.id, id: d.id }, r.status);
        }
        if (path.startsWith("/api/pty/input/")) {
            const id = decodeURIComponent(path.slice("/api/pty/input/".length));
            return origFetch("/v1/pty/" + encodeURIComponent(id) + "/input", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: init?.body || "{}"
            });
        }
        if (path.startsWith("/api/pty/resize/")) {
            const id = decodeURIComponent(path.slice("/api/pty/resize/".length));
            return origFetch("/v1/pty/" + encodeURIComponent(id) + "/resize", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: init?.body || "{}"
            });
        }
        if (path === "/api/skills") return origFetch("/v1/skills");
        if (path === "/api/build/projects") return jsonRes({ projects: [] });
        if (path === "/api/mcp/servers") return jsonRes({ servers: [] });
        if (path === "/api/sandbox/profiles") return jsonRes({ profiles: [] });
        if (path === "/api/config") return jsonRes({});
        return jsonRes({ ok: true });
    };

    const OrigEventSource = window.EventSource;
    if (OrigEventSource) {
        window.EventSource = function (url, opts) {
            if (typeof url === "string" && url.startsWith("/api/pty/stream/")) {
                const id = decodeURIComponent(url.slice("/api/pty/stream/".length));
                return new OrigEventSource("/v1/pty/" + encodeURIComponent(id) + "/stream", opts);
            }
            return new OrigEventSource(url, opts);
        };
        window.EventSource.prototype = OrigEventSource.prototype;
    }
})();
