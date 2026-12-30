import { Enum } from '@real-enums/core';

export class WorkspaceFixtureState extends Enum {
  static Populated = WorkspaceFixtureState.of('populated');
  static Empty = WorkspaceFixtureState.of('empty');
  static Loading = WorkspaceFixtureState.of('loading');
  static Error = WorkspaceFixtureState.of('error');
}

const closureResponses = new Map([
  [
    'cancel',
    {
      statusKey: 'cancelStatus',
      expected: 202,
      state: 'canceled',
      response: 'cancellation_requested',
    },
  ],
  [
    'complete',
    { statusKey: 'completeStatus', expected: 200, state: 'completed', response: 'completed' },
  ],
]);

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
    tasks: [sampleTask(id)],
  };
}

function sampleTask(id) {
  return {
    id: id === 'owner-1' ? 'message-1' : id + '-task',
    context_id: id,
    status: 'completed',
    created_at: '2026-12-01T10:00:00Z',
    entries: sampleEntries(id),
  };
}

function sampleEntries(id) {
  return [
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
  ];
}

export async function installFixture(page, options = {}) {
  const { control, pending } = fixtureState(options);
  await page.route('**/api/**', fixtureRoute(control, options, pending));
  return control;
}

function fixtureState(options) {
  const {
    sendStatus = 200,
    createStatus = 200,
    cancelStatus = 202,
    completeStatus = 200,
  } = options;
  const conversations = new Map();
  if (options.conversation) {
    conversations.set(options.conversation.id, options.conversation);
  }
  const send = fixtureGate(options.blockSend);
  const create = fixtureGate(options.blockCreate);
  const cancel = fixtureGate(options.blockCancel);
  return {
    control: {
      calls: [],
      item: structuredClone(work),
      conversations,
      sendStatus,
      releaseSend: send.release,
      releaseCreate: create.release,
      createStatus,
      releaseCancel: cancel.release,
      cancelStatus,
      completeStatus,
    },
    pending: { send: send.pending, create: create.pending, cancel: cancel.pending },
  };
}

function fixtureGate(blocked) {
  const { promise, resolve } = Promise.withResolvers();
  return { release: resolve, pending: blocked ? promise : undefined };
}

function fixtureRoute(control, options, pending) {
  const state = WorkspaceFixtureState.valueFor(options.state) ?? WorkspaceFixtureState.Populated;
  const creation = createWorkItemHandler(control, pending.create);
  const reads = workspaceReads(control, state, creation.read);
  return async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (!url.pathname.startsWith('/api/')) {
      return route.continue();
    }
    control.calls.push({
      path: url.pathname,
      search: url.search,
      method: request.method(),
      body: request.postData(),
    });
    if (url.pathname === '/api/a2a') {
      return fulfillAgentRPC(route, { control, options, pending: pending.send });
    }
    if (url.pathname === '/api/work-items' && request.method() === 'POST') {
      return creation.create(route);
    }
    return readWorkspace(route, url, {
      control,
      state,
      reads,
      conversationPage: options.conversationPage,
      cancel: pending.cancel,
    });
  };
}

async function fulfillAgentRPC(
  route,
  { control, options: { onSubscribe, omitAcceptedText }, pending },
) {
  const rpc = route.request().postDataJSON();
  if (rpc.method !== 'SendMessage') {
    return fulfillSubscription(route, await onSubscribe?.(control, rpc));
  }
  if (pending) {
    await pending;
  }
  return acceptMessage(route, control, rpc, omitAcceptedText);
}

function fulfillSubscription(route, event) {
  const events = Array.isArray(event) ? event : event ? [event] : [];
  return route.fulfill({
    contentType: 'text/event-stream',
    body: events.map(encodeEvent).join(''),
  });
}

function acceptMessage(route, control, rpc, omitAcceptedText) {
  if (control.sendStatus !== 200) {
    return route.fulfill({
      status: control.sendStatus,
      json: { message: 'Fixture delivery failed' },
    });
  }
  const message = rpc.params.message;
  const taskId = recordAcceptedMessage(control.conversations, message, omitAcceptedText);
  return route.fulfill({
    json: acceptedMessageResponse(rpc.id, { taskId, message, omitAcceptedText }),
  });
}

function encodeEvent(result) {
  return 'data: ' + JSON.stringify({ jsonrpc: '2.0', result }) + '\n\n';
}

function recordAcceptedMessage(conversations, message, omitAcceptedText) {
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
  conversation.tasks = [...conversation.tasks.filter((task) => task.id !== taskId), canonical];
  conversations.set(message.contextId, conversation);
  return taskId;
}

function acceptedMessageResponse(id, { taskId, message, omitAcceptedText }) {
  return {
    jsonrpc: '2.0',
    id,
    result: {
      task: {
        id: taskId,
        contextId: message.contextId,
        status: { state: 'TASK_STATE_COMPLETED' },
        history: omitAcceptedText ? [] : [message],
      },
    },
  };
}

function createWorkItemHandler(control, pending) {
  let createdItem;
  return {
    read: () => createdItem,
    async create(route) {
      if (pending) {
        await pending;
      }
      if (control.createStatus !== 200) {
        return route.fulfill({
          status: control.createStatus,
          json: { message: 'Creation unavailable' },
        });
      }
      const request = route.request().postDataJSON();
      const conversation = {
        id: 'created-1',
        name: '',
        expert_id: 'lead',
        is_foreman: true,
        work_item_id: 'created-work-1',
        tasks: [],
      };
      control.conversations.set(conversation.id, conversation);
      createdItem = newWorkItem(control.item, request, conversation.work_item_id);
      control.finishStartup = (status) =>
        finishStartup(createdItem, status, { conversation, description: request.description });
      control.createdItem = createdItem;
      return route.fulfill({ status: 201, json: createdItem });
    },
  };
}

function newWorkItem(item, request, id) {
  return {
    ...item,
    id,
    title: request.title,
    description: request.description,
    repository: { ...item.repository, name: request.repository },
    foreman: { expert_id: 'lead' },
    status: 'pending',
    status_reason: 'foreman_startup_pending',
    experts: {},
  };
}

function finishStartup(item, status, { conversation, description }) {
  item.status = status;
  if (status === 'open') {
    item.foreman.session_id = conversation.id;
    delete item.status_reason;
    conversation.tasks = [
      {
        id: 'opening-task',
        context_id: conversation.id,
        status: 'working',
        entries: [{ id: 'opening-message', role: 'user', kind: 'message', text: description }],
      },
    ];
  } else {
    item.status_reason = 'foreman_startup_failed';
  }
}

function workspaceReads({ item }, state, created) {
  return new Map([
    [
      '/api/teams',
      () => ({ teams: [{ id: teamID, name: 'Delivery', archived: false, feedback: [] }] }),
    ],
    ['/api/sandbox-templates', () => ({ sandbox_templates: [template] })],
    ['/api/repositories', () => ({ repositories: [repositoryView(item)] })],
    ['/api/work-items', () => ({ items: state === WorkspaceFixtureState.Empty ? [] : [item] })],
    ['/api/work-items/created-work-1', created],
  ]);
}

function repositoryView(item) {
  return {
    ...item.repository,
    default_branch: item.repository.base_branch,
    available: true,
    archived: false,
    assignment_version: 1,
    team_id: teamID,
    sandbox_template: template,
  };
}

function readWorkspace(route, url, fixture) {
  if (fixture.state === WorkspaceFixtureState.Loading) {
    // Keep reads pending until the page closes.
    return;
  }
  if (fixture.state === WorkspaceFixtureState.Error) {
    return route.fulfill({ status: 503, json: { message: 'Briquettes unavailable' } });
  }
  return readReadyWorkspace(route, url, fixture);
}

function readReadyWorkspace(route, url, { control, reads, conversationPage, cancel }) {
  const { pathname } = url;
  const action = pathname.split('/').at(-1);
  const closure = closureResponses.get(action);
  if (closure) {
    return closeWorkItem(route, control, closure, action === 'cancel' ? cancel : undefined);
  }
  const read = reads.get(pathname);
  if (read) {
    return route.fulfill({ json: read() });
  }
  if (pathname.startsWith('/api/work-items/') && !pathname.includes('/conversations/')) {
    return route.fulfill({ json: control.item });
  }
  return readConversation(route, url, { control, conversationPage });
}

async function closeWorkItem(route, control, closure, pending) {
  if (pending) {
    await pending;
  }
  const status = control[closure.statusKey];
  if (status !== closure.expected) {
    return route.fulfill({ status, json: { message: 'Closure not confirmed' } });
  }
  control.item.status = closure.state;
  control.item.summary = route.request().postDataJSON()?.summary;
  return route.fulfill({
    status,
    json: { status: closure.response },
  });
}

function readConversation(route, url, { control, conversationPage }) {
  const { pathname } = url;
  if (pathname.startsWith('/api/conversations')) {
    return route.fulfill({ status: 404, json: { message: 'Conversation collection removed' } });
  }
  const { id, itemID, taskID } = conversationPath(pathname);
  const conversation = control.conversations.get(id) || detail(id);
  if (itemID !== undefined && itemID !== conversation.work_item_id) {
    return route.fulfill({ status: 404, json: { message: 'Conversation not found' } });
  }
  if (pathname.includes('/tasks/')) {
    const task = conversation.tasks.find((entry) => entry.id === taskID);
    return route.fulfill({ json: task || conversation.tasks[0] });
  }
  return route.fulfill({ json: conversationPage ? conversationPage(url, control) : conversation });
}

function conversationPath(pathname) {
  const parts = pathname.split('/');
  const contextIndex = parts.indexOf('conversations') + 1;
  return {
    id: parts[contextIndex],
    itemID: parts[2] === 'work-items' ? parts[3] : undefined,
    taskID: parts[contextIndex + 2],
  };
}
