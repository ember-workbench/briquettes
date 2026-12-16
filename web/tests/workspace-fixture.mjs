// Shared REST fixtures for rendered React/Ember comparisons and browser workflows.
export const work = {
  id: 'work-1',
  title: 'Fix worker recovery',
  description:
    'Recover interrupted work without duplicating messages.\n\nKeep every handoff visible and preserve the operator’s intent.',
  repository: {
    name: 'briquettes',
    url: 'https://github.com/example/briquettes.git',
    base_branch: 'main',
  },
  status: 'open',
  cancellation_requested: false,
  caller: { actor_name: 'foreman', actor_id: 'owner' },
  foreman: { actor_id: 'owner', session_id: 'owner-1' },
  experts: {
    spec: {
      session_id: 'expert-1',
      tasks: [{ task_id: 'spec-1', caller: { actor_name: 'foreman', actor_id: 'owner' } }],
    },
    implement: {
      session_id: 'implement-1',
      tasks: [{ task_id: 'implement-1', caller: { actor_name: 'foreman', actor_id: 'owner' } }],
    },
    review: {
      session_id: '',
      tasks: [
        { task_id: 'review-request-1', caller: { actor_name: 'foreman', actor_id: 'owner' } },
      ],
    },
  },
  sandbox: { status: 'prepared' },
};
export function detail(id) {
  return {
    id,
    name: 'Worker recovery',
    role: id === 'owner-1' ? 'foreman' : id === 'expert-1' ? 'spec' : 'implement',
    work_item_id: work.id,
    tasks: [
      {
        id: id === 'owner-1' ? 'message-1' : id + '-task',
        context_id: id,
        status: 'completed',
        created_at: '2026-12-01T10:00:00Z',
        entries: [
          {
            id: id + '-user',
            role: 'user',
            kind: 'message',
            text: 'Investigate worker recovery and keep the team in view.',
          },
          {
            id: id + '-agent',
            role: 'agent',
            kind: 'message',
            text: 'I traced the interrupted request. We can reconcile by message identity before retrying.\n\n| Check | Result |\n| --- | --- |\n| Canonical history | Preserved |\n| Duplicate delivery | Prevented |',
          },
          {
            id: id + '-tool',
            role: 'agent',
            kind: 'tool',
            tool_name: 'read_file',
            text: JSON.stringify({
              name: 'read_file',
              args: { path: 'internal/conversations/service.go' },
              response: { result: 'Recovery keeps the original message identity.' },
            }),
          },
          {
            id: id + '-summary',
            role: 'agent',
            kind: 'message',
            text: 'The specification is ready. Implementation can proceed with the existing API boundary.',
          },
        ],
      },
    ],
  };
}
export async function installFixture(
  page,
  {
    state = 'populated',
    sendStatus = 200,
    omitAcceptedText = false,
    blockSend = false,
    conversation: suppliedConversation,
    onSubscribe,
    conversationPage,
    blockCreate = false,
    createStatus = 200,
    blockCancel = false,
    cancelStatus = 200,
  } = {},
) {
  const item = structuredClone(work);
  const calls = [];
  const conversations = new Map();
  if (suppliedConversation) conversations.set(suppliedConversation.id, suppliedConversation);
  let releaseSend;
  const sendGate = new Promise((resolve) => {
    releaseSend = resolve;
  });
  let releaseCreate, releaseCancel;
  const createGate = new Promise((resolve) => {
    releaseCreate = resolve;
  });
  const cancelGate = new Promise((resolve) => {
    releaseCancel = resolve;
  });
  const control = {
    calls,
    item,
    conversations,
    sendStatus,
    releaseSend,
    releaseCreate,
    createStatus,
    releaseCancel,
    cancelStatus,
  };
  await page.route('**/api/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (!url.pathname.startsWith('/api/')) return route.continue();
    calls.push({
      path: url.pathname,
      search: url.search,
      method: request.method(),
      body: request.postData(),
    });
    if (url.pathname === '/api/a2a') {
      const rpc = request.postDataJSON();
      if (rpc.method !== 'SendMessage') {
        const event = await onSubscribe?.(control, rpc);
        const events = Array.isArray(event) ? event : event ? [event] : [];
        return route.fulfill({
          contentType: 'text/event-stream',
          body: events
            .map((result) => 'data: ' + JSON.stringify({ jsonrpc: '2.0', result }) + '\n\n')
            .join(''),
        });
      }
      if (blockSend) await sendGate;
      if (control.sendStatus !== 200)
        return route.fulfill({
          status: control.sendStatus,
          json: { message: 'Fixture delivery failed' },
        });
      const message = rpc.params.message;
      const taskId = message.taskId || 'accepted-' + message.messageId;
      const canonical = {
        id: taskId,
        context_id: message.contextId,
        status: 'completed',
        entries: omitAcceptedText
          ? []
          : [{ id: message.messageId, role: 'user', kind: 'message', text: message.parts[0].text }],
      };
      const conversation = conversations.get(message.contextId) || detail(message.contextId);
      conversation.tasks = [...conversation.tasks.filter((t) => t.id !== taskId), canonical];
      conversations.set(message.contextId, conversation);
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: rpc.id,
          result: {
            task: {
              id: taskId,
              contextId: message.contextId,
              status: { state: 'TASK_STATE_COMPLETED' },
              history: omitAcceptedText ? [] : [message],
            },
          },
        },
      });
    }
    if (url.pathname === '/api/conversations' && request.method() === 'POST') {
      if (blockCreate) await createGate;
      if (control.createStatus !== 200)
        return route.fulfill({
          status: control.createStatus,
          json: { message: 'Creation unavailable' },
        });
      const creation = request.postDataJSON();
      const conversation = { id: 'created-1', name: creation.name, role: 'foreman', tasks: [] };
      conversations.set(conversation.id, conversation);
      return route.fulfill({ json: conversation });
    }
    if (state === 'loading') return; // Keep reads pending until the page closes.
    if (state === 'error')
      return route.fulfill({ status: 503, json: { message: 'Briquettes unavailable' } });
    let body;
    if (url.pathname.endsWith('/cancel')) {
      if (blockCancel) await cancelGate;
      if (control.cancelStatus !== 200)
        return route.fulfill({
          status: control.cancelStatus,
          json: { message: 'Cancel unavailable' },
        });
      item.cancellation_requested = true;
      body = { status: 'cancellation_requested' };
    } else if (url.pathname === '/api/work-items')
      body = { items: state === 'empty' ? [] : [item] };
    else if (url.pathname.startsWith('/api/work-items/')) body = item;
    else if (url.pathname === '/api/conversations')
      body = {
        items:
          state === 'empty' ? [] : [{ id: 'owner-1', name: 'Worker recovery', role: 'foreman' }],
      };
    else {
      const id = url.pathname.split('/')[3];
      const conversation = conversations.get(id) || detail(id);
      if (!url.pathname.includes('/tasks/') && conversationPage)
        return route.fulfill({ json: conversationPage(url, control) });
      body = url.pathname.includes('/tasks/')
        ? conversation.tasks.find((t) => t.id === url.pathname.split('/')[5]) ||
          conversation.tasks[0]
        : conversation;
    }
    await route.fulfill({ json: body });
  });
  return control;
}
