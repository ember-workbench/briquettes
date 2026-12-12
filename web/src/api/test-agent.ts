import { HITL, type Task, type TaskView } from './tasks';
/** Native provider fixture for the existing workspace behavior tests. */
export function nativeTask(view: TaskView): Task {
  return {
    id: view.id,
    contextId: view.context_id,
    status: {
      state: `TASK_STATE_${view.status.toUpperCase()}` as Task['status']['state'],
      ...(view.question
        ? {
            message: {
              messageId: 'question-message',
              role: 'ROLE_AGENT',
              parts: [],
              extensions: [HITL],
              metadata: {
                [HITL]: {
                  type: 'ask_user_request',
                  id: view.question.id,
                  questions: view.question.questions.map((q) => ({
                    question: q.text,
                    choices: q.choices,
                    multiple: q.multiple,
                  })),
                },
              },
            },
          }
        : {}),
    },
    history: view.entries.map((e) => ({
      messageId: e.id,
      role: e.role === 'user' ? 'ROLE_USER' : 'ROLE_AGENT',
      parts: [{ text: e.text }],
    })),
  };
}
export async function nativeSendResponse(response: Response): Promise<Response> {
  if (!response.ok) return response;
  const view = await response.json();
  if (view?.jsonrpc === '2.0') return Response.json(view);
  const task = view?.entries && typeof view.status === 'string' ? nativeTask(view) : view;
  return new Response(JSON.stringify({ jsonrpc: '2.0', id: 'send', result: { task } }), {
    headers: { 'Content-Type': 'application/json' },
  });
}
export function idleTaskStream(signal?: AbortSignal | null): Response {
  return new Response(
    new ReadableStream({
      start(controller) {
        signal?.addEventListener('abort', () => controller.close(), { once: true });
      },
    }),
    { headers: { 'Content-Type': 'text/event-stream' } },
  );
}
