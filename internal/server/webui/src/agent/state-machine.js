/* =========================================================
   BUILD MODE STATE MACHINE (Planner -> Executor -> Final)
   ========================================================= */
import { state } from "../state.js";
import { callChatModel } from "./chat-client.js";
import { getActiveToolSchemas, executeTool } from "../tools/index.js";
import { setMessageGoal, clearMessageGoal } from "../components/chat-tool-badges.js";

export const AGENT_STATES = {
    PLANNER: "PLANNER",
    EXECUTOR: "EXECUTOR",
    FINAL: "FINAL"
};

const PLANNER_READ_ONLY_TOOLS = new Set(["read_file", "list_dir", "grep_search", "web_search"]);

/**
 * Resolves the model ID to use for a given state, allowing dynamic per-state model switching.
 */
export function resolveStateModel(stateName, defaultModel, session = null) {
    const key = String(stateName || "").toUpperCase();
    const sessionOverride = session?.stateModels?.[key];
    if (sessionOverride) return sessionOverride;

    const cfg = state.config?.Agent || {};
    if (key === AGENT_STATES.PLANNER && cfg.PlannerModel) return cfg.PlannerModel;
    if (key === AGENT_STATES.EXECUTOR && cfg.ExecutorModel) return cfg.ExecutorModel;
    if (key === AGENT_STATES.FINAL && cfg.FinalModel) return cfg.FinalModel;
    return defaultModel;
}

/**
 * Parses a structured { goal, plan, files } JSON block from the Planner's output,
 * falling back gracefully to plain text.
 */
function parsePlannerOutput(rawText, fallbackUserText) {
    const text = String(rawText || "").trim();
    const jsonMatch = text.match(/```json\s*([\s\S]*?)```/i) || text.match(/(\{[\s\S]*\})/);
    if (jsonMatch) {
        try {
            const parsed = JSON.parse(jsonMatch[1]);
            return {
                goal: String(parsed.goal || fallbackUserText).slice(0, 140),
                plan: Array.isArray(parsed.steps) ? parsed.steps.join("\n") : String(parsed.plan || text),
                files: Array.isArray(parsed.files) ? parsed.files : []
            };
        } catch (_) {}
    }
    const firstLine = text.split("\n").find(l => l.trim()) || fallbackUserText;
    return {
        goal: firstLine.replace(/^#+\s*/, "").slice(0, 140),
        plan: text || fallbackUserText,
        files: []
    };
}

/**
 * Runs the isolated Planner phase in Build Mode.
 * Reads necessary files without polluting `session.messages`, sets the shining Goal
 * under the action badges, and returns a concise directive for the Executor.
 */
export async function runPlannerPhase({
    userText,
    session,
    defaultModel,
    signal,
    currentAIMessage
}) {
    const plannerModel = resolveStateModel(AGENT_STATES.PLANNER, defaultModel, session);
    const readOnlyTools = (getActiveToolSchemas() || []).filter(t => PLANNER_READ_ONLY_TOOLS.has(t?.function?.name));

    const plannerMessages = [
        {
            role: "system",
            content: [
                "You are the Planner in a Planner -> Executor workflow.",
                "1. Briefly inspect only the necessary files using read-only tools.",
                "2. Do NOT edit files or run commands.",
                "3. Respond with a concise JSON block:",
                '```json\n{ "goal": "Short 5-10 word goal", "steps": ["step 1", "step 2"], "files": ["path/to/file"] }\n```'
            ].join("\n")
        },
        {
            role: "user",
            content: userText
        }
    ];

    let finalPlannerText = "";
    const MAX_PLANNER_ROUNDS = 4;

    for (let r = 0; r < MAX_PLANNER_ROUNDS; r++) {
        if (signal?.aborted) break;
        const res = await callChatModel(plannerMessages, {
            model: plannerModel,
            tools: readOnlyTools,
            signal
        });
        const msg = res?.message;
        if (!msg) break;

        plannerMessages.push(msg);
        if (msg.content) finalPlannerText = msg.content;

        if (!Array.isArray(msg.tool_calls) || msg.tool_calls.length === 0) {
            break;
        }

        for (const tc of msg.tool_calls) {
            if (signal?.aborted) break;
            let args = {};
            try {
                args = typeof tc.function?.arguments === "string"
                    ? JSON.parse(tc.function.arguments || "{}")
                    : (tc.function?.arguments || {});
            } catch (_) {}
            const toolResult = await executeTool(tc.function?.name, args, null, { abortController: { signal } });
            plannerMessages.push({
                role: "tool",
                tool_call_id: tc.id,
                name: tc.function?.name,
                content: typeof toolResult === "string" ? toolResult : JSON.stringify(toolResult)
            });
        }
    }

    const parsed = parsePlannerOutput(finalPlannerText, userText);
    setMessageGoal(currentAIMessage, parsed.goal);

    return {
        goal: parsed.goal,
        plan: parsed.plan,
        files: parsed.files
    };
}

export { setMessageGoal, clearMessageGoal };
