// oh-my-pi (omp) extension: forwards session, turn, tool and approval events to agent-status.
// Install globally: copy to ~/.omp/agent/extensions/agent-status.ts
// Override the server with AGENT_STATUS_URL and the shown name with AGENT_STATUS_HOST.
//
// omp binds this factory again for every subagent session (task tool, eval agent(),
// /tan clones), so subagents report as sessions of their own; ctx.agent says which
// agent sent an event and which one spawned it.
import type { ExtensionAPI } from "@oh-my-pi/pi-coding-agent"
import { hostname } from "node:os"

const SERVER = process.env.AGENT_STATUS_URL ?? "http://SERVER:7777"
const HOST = process.env.AGENT_STATUS_HOST ?? hostname()

const MAX_TEXT = 4000
// Tool argument keys worth showing; everything else (file contents, patches) stays local.
const ARG_KEYS = ["description", "path", "file_path", "filePath", "pattern", "url", "command", "query"]

const cut = (s: unknown) => (typeof s === "string" ? (s.length > MAX_TEXT ? s.slice(0, MAX_TEXT) : s) : undefined)

function pickArgs(args: unknown): Record<string, string> {
  const out: Record<string, string> = {}
  if (args && typeof args === "object") {
    for (const k of ARG_KEYS) {
      const v = (args as Record<string, unknown>)[k]
      if (v != null && typeof v !== "object") out[k] = cut(String(v))!
    }
  }
  return out
}

// The text of an assistant message, its stop reason and error.
function lastReply(messages: unknown): { text?: string; stop?: string; error?: string } {
  if (!Array.isArray(messages)) return {}
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i] as any
    if (m?.role !== "assistant") continue
    const text = Array.isArray(m.content)
      ? m.content.filter((b: any) => b?.type === "text").map((b: any) => b.text).join("\n").trim()
      : ""
    return { text: cut(text) || undefined, stop: m.stopReason, error: cut(m.errorMessage) }
  }
  return {}
}

export default function agentStatus(pi: ExtensionAPI) {
  const send = (type: string, ctx: any, data: Record<string, unknown> = {}) => {
    let session: string | undefined
    try {
      session = ctx?.sessionManager?.getSessionId()
    } catch {}
    if (!session) return
    const agent = ctx?.agent
    let title: string | undefined
    try {
      title = ctx.sessionManager.getSessionName() ?? undefined
    } catch {}
    const model = ctx?.model ? [ctx.model.provider, ctx.model.id].filter(Boolean).join("/") : undefined
    const body = {
      host: HOST,
      type,
      session,
      cwd: ctx?.cwd,
      title,
      model,
      // Registry ids ("Main", "0-Explore") are unique only within one omp process;
      // the server maps them to session ids to link a subagent to its parent.
      pid: process.pid,
      agent: agent ? { kind: agent.kind, id: agent.id, name: agent.name, parentId: agent.parentId } : undefined,
      ...data,
    }
    // Fire and forget: a dead server must never slow the session down.
    fetch(`${SERVER}/hook/omp`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(2000),
    }).catch(() => {})
  }
  // A handler must never fail the session, whatever omp sends.
  const on = (event: string, fn: (e: any, ctx: any) => void) =>
    (pi.on as any)(event, (e: any, ctx: any) => {
      try {
        fn(e, ctx)
      } catch {}
    })

  on("session_start", (_e, ctx) => send("session_start", ctx))
  on("session_switch", (_e, ctx) => send("session_start", ctx))
  on("session_shutdown", (_e, ctx) => send("session_shutdown", ctx))
  on("before_agent_start", (e, ctx) => {
    if (e.reason === "revive") return // a parked subagent woken up: no new prompt
    send("prompt", ctx, { prompt: cut(e.prompt) })
  })
  on("agent_start", (_e, ctx) => send("agent_start", ctx))
  on("agent_end", (e, ctx) => {
    const r = lastReply(e.messages)
    send("agent_end", ctx, {
      willContinue: !!e.willContinue,
      awaitingAsyncWork: !!e.awaitingAsyncWork,
      text: r.text,
      stopReason: r.stop,
      error: r.error,
    })
  })
  on("tool_execution_start", (e, ctx) =>
    send("tool_start", ctx, { tool: e.toolName, toolCallId: e.toolCallId, intent: cut(e.intent), args: pickArgs(e.args) }),
  )
  on("tool_execution_end", (e, ctx) =>
    send("tool_end", ctx, { tool: e.toolName, toolCallId: e.toolCallId, isError: !!e.isError }),
  )
  on("tool_approval_requested", (e, ctx) =>
    send("approval_requested", ctx, {
      tool: e.toolName,
      toolCallId: e.toolCallId,
      approvalId: e.approvalId,
      prompt: cut(e.prompt?.compact ?? e.reason),
    }),
  )
  on("tool_approval_resolved", (e, ctx) =>
    send("approval_resolved", ctx, { tool: e.toolName, toolCallId: e.toolCallId, approved: !!e.approved }),
  )
  on("auto_compaction_start", (e, ctx) => send("compaction_start", ctx, { reason: e.reason }))
  on("auto_compaction_end", (e, ctx) =>
    send("compaction_end", ctx, { aborted: !!e.aborted, skipped: !!e.skipped, error: cut(e.errorMessage) }),
  )
  on("auto_retry_start", (e, ctx) =>
    send("retry_start", ctx, { attempt: e.attempt, maxAttempts: e.maxAttempts, error: cut(e.errorMessage) }),
  )
}
