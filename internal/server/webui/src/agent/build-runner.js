/* =========================================================
   BUILD MODE RUNNER (From-Scratch State Machine)
   States: PLAN (read-only) -> BUILD (edit/exec) -> FINAL
   ========================================================= */
import { state } from "../state/index.js";
import { callChatModel } from "./chat-client.js";
import { getActiveToolSchemas, executeTool, onToolStart, onToolComplete, onToolError } from "../tools/index.js";
import { addToolBadge, addThoughtTrace, clearAIStream, updateAIStream, finalizeStopped } from "../components/chat-ui.js";
import { setMessageGoal, clearMessageGoal } from "../components/chat-tool-badges.js";
import { finalizeTurnFilesChanged } from "../components/files-changed-bar.js";
import { saveStoredChats } from "../services/storage.js";
import { AGENT_STATES, resolveStateModel } from "./state-machine.js";

const PLAN_TOOLS = new Set(["read_file", "list_dir", "grep_search", "web_search"]);
const BUILD_TOOLS = new Set([
    "read_file",
    "write_file",
    "replace_file_content",
    "multi_replace_file_content",
    "list_dir",
    "grep_search",
    "run_task",
    "manage_tasks"
]);

function filterTools(allowedSet) {
    return (getActiveToolSchemas() || []).filter(t => allowedSet.has(t?.function?.name));
}

function parsePlan(rawText, fallback) {
    const text = String(rawText || "").trim();
    const match = text.match(/```json\s*([\s\S]*?)```/i) || text.match(/(\{[\s\S]*\})/);
    if (match) {
        try {
            const parsed = JSON.parse(match[1]);
            return {
                goal: String(parsed.goal || fallback).slice(0, 140),
                plan: Array.isArray(parsed.steps) ? parsed.steps.join("\n") : String(parsed.plan || text)
            };
        } catch (_) {}
    }
    return {
        goal: (text.split("\n").find(l => l.trim()) || fallback).slice(0, 140),
        plan: text || fallback
    };
}

/**
 * Runs Build Mode from scratch with separated PLAN and BUILD toolsets.
 */
export async function runBuildModeAgent({
    userText,
    session,
    chatId,
    currentAIMessage,
    selectedModel,
    signal,
    overallStartTime
}) {
    const turnModifiedFiles = new Set();
    const initialChangesMap = new Map();
    let hasRunTools = false;

    try {
        // ── STATE 1: PLAN (Read-only, isolated context) ──────────────────────
        const plannerModel = resolveStateModel(AGENT_STATES.PLANNER, selectedModel, session);
        const planTools = filterTools(PLAN_TOOLS);
        const planMessages = [
            {
                role: "system",
                content: [
                    "You are the PLAN state in Build Mode.",
                    "Use ONLY read-only tools to inspect the relevant files.",
                    "Do NOT edit files or run commands.",
                    "Return a concise JSON block:",
                    '```json\n{ "goal": "Short 5-10 word goal", "steps": ["step 1", "step 2"] }\n```'
                ].join("\n")
            },
            { role: "user", content: userText }
        ];

        let planText = "";
        for (let r = 0; r < 4; r++) {
            if (signal?.aborted) {
                finalizeStopped(currentAIMessage, overallStartTime, hasRunTools);
                return;
            }
            const res = await callChatModel(planMessages, {
                model: plannerModel,
                tools: planTools,
                signal
            });
            const msg = res?.message;
            if (!msg) break;
            planMessages.push(msg);
            if (msg.content) planText = msg.content;
            if (!Array.isArray(msg.tool_calls) || msg.tool_calls.length === 0) break;

            for (const tc of msg.tool_calls) {
                let args = {};
                try {
                    args = typeof tc.function?.arguments === "string"
                        ? JSON.parse(tc.function.arguments || "{}")
                        : (tc.function?.arguments || {});
                } catch (_) {}
                const out = await executeTool(tc.function?.name, args, null, state.activeGenerations[chatId]);
                planMessages.push({
                    role: "tool",
                    tool_call_id: tc.id,
                    name: tc.function?.name,
                    content: typeof out === "string" ? out : JSON.stringify(out)
                });
            }
        }

        const { goal, plan } = parsePlan(planText, userText);
        setMessageGoal(currentAIMessage, goal);

        // ── STATE 2: BUILD (Edit/Exec tools only) ────────────────────────────
        const executorModel = resolveStateModel(AGENT_STATES.EXECUTOR, selectedModel, session);
        const buildTools = filterTools(BUILD_TOOLS);
        const buildDirective = {
            role: "system",
            content: `You are the BUILD state in Build Mode.\nGoal: ${goal}\nPlan:\n${plan}\nExecute the plan cleanly using your build/edit tools, then provide a concise final response.`
        };

        for (let round = 0; round < 20; round++) {
            if (signal?.aborted) {
                finalizeStopped(currentAIMessage, overallStartTime, hasRunTools);
                return;
            }

            const workingMessages = [buildDirective, ...session.messages];
            let finalDisplay = "";
            const res = await callChatModel(workingMessages, {
                model: executorModel,
                tools: buildTools,
                signal,
                onChunk: (_chunk, accumulated) => {
                    finalDisplay = accumulated;
                    updateAIStream(currentAIMessage, accumulated, false);
                }
            });

            const msg = res?.message;
            if (!msg) break;

            const toolCalls = Array.isArray(msg.tool_calls) ? msg.tool_calls : [];
            if (toolCalls.length === 0) {
                // ── STATE 3: FINAL ───────────────────────────────────────────
                clearMessageGoal(currentAIMessage);
                const finalText = msg.content || finalDisplay || "";
                updateAIStream(currentAIMessage, finalText, true);
                session.messages.push({ role: "assistant", content: finalText });
                saveStoredChats();
                break;
            }

            hasRunTools = true;
            if (finalDisplay) {
                addThoughtTrace(currentAIMessage, finalDisplay);
                clearAIStream(currentAIMessage);
            }
            session.messages.push(msg);

            for (const tc of toolCalls) {
                const name = tc.function?.name;
                let args = {};
                try {
                    args = typeof tc.function?.arguments === "string"
                        ? JSON.parse(tc.function.arguments || "{}")
                        : (tc.function?.arguments || {});
                } catch (_) {}

                const badgeEl = addToolBadge(currentAIMessage, name, args);
                onToolStart(name, args, badgeEl);
                try {
                    const result = await executeTool(name, args, badgeEl, state.activeGenerations[chatId]);
                    onToolComplete(name, args, badgeEl, result);
                    if (args?.path && ["write_file", "replace_file_content", "multi_replace_file_content"].includes(name)) {
                        turnModifiedFiles.add(args.path);
                    }
                    session.messages.push({
                        role: "tool",
                        tool_call_id: tc.id,
                        name,
                        content: typeof result === "string" ? result : JSON.stringify(result)
                    });
                } catch (toolErr) {
                    onToolError(name, args, badgeEl, toolErr);
                    session.messages.push({
                        role: "tool",
                        tool_call_id: tc.id,
                        name,
                        content: `Error: ${toolErr?.message || toolErr}`
                    });
                }
            }
            saveStoredChats();
        }
    } finally {
        clearMessageGoal(currentAIMessage);
        await finalizeTurnFilesChanged(session, currentAIMessage, turnModifiedFiles, initialChangesMap);
    }
}
