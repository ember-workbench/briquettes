// Shared REST fixtures for rendered React/Ember comparisons and browser workflows.
const teamID = '11111111-1111-4111-8111-111111111111';
const template = {
  id: '22222222-2222-4222-8222-222222222222',
  name: 'development',
  readiness: 'ready',
  archived: false,
};
export const work = {
  id: 'work-1',
  title: 'Fix worker recovery',
  description:
    'Recover interrupted work without duplicating messages.\n\nKeep every handoff visible and preserve the user’s intent.',
  repository: {
    id: 'briquettes',
    name: 'briquettes',
    url: 'https://github.com/example/briquettes.git',
    base_branch: 'main',
  },
  status: 'open',
  cancellation_requested: false,
  foreman: { expert_id: 'lead', session_id: 'owner-1' },
  experts: {
    spec: {
      session_id: 'expert-1',
      delegations: [{ delegation_id: 'spec-1' }],
    },
    implement: {
      session_id: 'implement-1',
      delegations: [{ delegation_id: 'implement-1' }],
    },
    review: {
      session_id: '',
      delegations: [{ delegation_id: 'review-request-1' }],
    },
  },
  sandbox_template: { id: template.id, name: template.name },
  sandbox: { status: 'prepared' },
};
export function detail(id) {
  return {
    id,
    name: 'Worker recovery',
    is_foreman: id === 'owner-1',
    expert_id: id === 'owner-1' ? 'lead' : id === 'expert-1' ? 'spec' : 'implement',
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
    cancelStatus = 202,
    completeStatus = 200,
  } = {},
) {
  const item = structuredClone(work);
  const calls = [];
  const conversations = new Map();
  let createdItem;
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
    completeStatus,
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
    if (url.pathname === '/api/work-items' && request.method() === 'POST') {
      if (blockCreate) await createGate;
      if (control.createStatus !== 200)
        return route.fulfill({
          status: control.createStatus,
          json: { message: 'Creation unavailable' },
        });
      const creation = request.postDataJSON();
      const conversation = {
        id: 'created-1',
        name: '',
        expert_id: 'lead',
        is_foreman: true,
        work_item_id: 'created-work-1',
        tasks: [],
      };
      conversations.set(conversation.id, conversation);
      createdItem = {
        ...item,
        id: conversation.work_item_id,
        title: creation.title,
        description: creation.description,
        repository: { ...item.repository, name: creation.repository },
        foreman: { expert_id: 'lead' },
        status: 'pending',
        status_reason: 'foreman_startup_pending',
        experts: {},
      };
      control.finishStartup = (status) => {
        createdItem.status = status;
        if (status === 'open') {
          createdItem.foreman.session_id = conversation.id;
          delete createdItem.status_reason;
          conversation.tasks = [{
            id: 'opening-task', context_id: conversation.id, status: 'working',
            entries: [{ id: 'opening-message', role: 'user', kind: 'message', text: creation.description }],
          }];
        } else {
          createdItem.status_reason = 'foreman_startup_failed';
        }
      };
      control.createdItem = createdItem;
      return route.fulfill({ status: 201, json: createdItem });
    }
    if (state === 'loading') return; // Keep reads pending until the page closes.
    if (state === 'error')
      return route.fulfill({ status: 503, json: { message: 'Briquettes unavailable' } });
    let body;
    if (url.pathname.endsWith('/cancel') || url.pathname.endsWith('/complete')) {
      const completing = url.pathname.endsWith('/complete');
      if (!completing && blockCancel) await cancelGate;
      const expected = completing ? 200 : 202;
      const status = completing ? control.completeStatus : control.cancelStatus;
      if (status !== expected)
        return route.fulfill({ status, json: { message: 'Closure not confirmed' } });
      item.status = completing ? 'completed' : 'canceled';
      item.summary = request.postDataJSON()?.summary;
      return route.fulfill({ status, json: { status: completing ? 'completed' : 'cancellation_requested' } });
    } else if (url.pathname === '/api/teams')
      body = { teams: [{ id: teamID, name: 'Delivery', archived: false, feedback: [] }] };
    else if (url.pathname === '/api/sandbox-templates') body = { sandbox_templates: [template] };
    else if (url.pathname === '/api/repositories')
      body = {
        repositories: [
          {
            ...item.repository,
            default_branch: item.repository.base_branch,
            available: true,
            archived: false,
            assignment_version: 1,
            team_id: teamID,
            sandbox_template: template,
          },
        ],
      };
    else if (url.pathname === '/api/work-items') body = { items: state === 'empty' ? [] : [item] };
    else if (url.pathname === '/api/work-items/created-work-1') body = createdItem;
    else if (
      url.pathname.startsWith('/api/work-items/') &&
      !url.pathname.includes('/conversations/')
    )
      body = item;
    else if (url.pathname.startsWith('/api/conversations'))
      return route.fulfill({ status: 404, json: { message: 'Conversation collection removed' } });
    else {
      const parts = url.pathname.split('/');
      const contextIndex = parts.indexOf('conversations') + 1;
      const id = parts[contextIndex];
      const conversation = conversations.get(id) || detail(id);
      const itemID = parts[2] === 'work-items' ? parts[3] : undefined;
      if (itemID !== undefined && itemID !== conversation.work_item_id)
        return route.fulfill({ status: 404, json: { message: 'Conversation not found' } });
      if (!url.pathname.includes('/tasks/') && conversationPage)
        return route.fulfill({ json: conversationPage(url, control) });
      body = url.pathname.includes('/tasks/')
        ? conversation.tasks.find((t) => t.id === parts[contextIndex + 2]) || conversation.tasks[0]
        : conversation;
    }
    await route.fulfill({ json: body });
  });
  return control;
}
