# Briquettes

Briquettes coordinates specialist work through a foreman and a shared work item.

## Language

**User** is a person authorized to use the shared **Workspace**.

**Browser session**:
A **User**’s authenticated access to the **Workspace**, renewable through
authenticated workspace access and subject to periodic verification of GitHub
team membership.

**Actor**:
An authenticated **User** or agent session whose identity is independent of
any **Work item**. A **Work item** records which **Actor** performed each
lifecycle action without granting that **Actor** exclusive control.

**Workspace**:
The shared set of **Conversations** and **Work items** through which **Users**
direct and monitor work in one Briquettes deployment.

**Context**:
The continuity shared by related **Tasks** and **Messages**, identified by a
context ID. It does not require a separate client-managed resource.

**Conversation**:
User-facing wording for related interactions in a **Context**, not a separate
execution or identity.
The agent platform manages the **Conversation** and its history.

**Delegation**:
A **Foreman**’s request for an assigned **Expert** to perform work on a **Work item**.
Briquettes tracks delivery of the request and follow-up **Messages** and records
response notifications for that **Delegation**.

**Expert response event**:
A saved status update for a **Delegation** that may prompt the **Foreman**
to read a response. The agent platform remains the source of the answer.

**Delegation ID**:
Briquettes’s identifier for a **Delegation**, retained across follow-up **Messages**
to the same **Expert**. It exists before the agent platform acknowledges a **Task**.
_Avoid_: Task ID when referring to the Briquettes identifier.

**Task**:
An execution managed by the agent platform within a **Context**, with its own
identity, lifecycle, history and artifacts. A **Task** can pause for input and
contain multiple exchanges.
_Avoid_: Conversation message (for the execution as a whole)

**Message**:
A user- or agent-authored exchange within a **Context** or **Task**,
distinct from the execution itself.

**Work item**:
The shared goal for a repository that coordinates **Delegations** and delivery.
It owns its **Team assignment** and **Expert assignments**, retains its **Sandbox template**,
and records the **Actor** and time of each lifecycle action.

**Sandbox**:
A shared execution environment dedicated to one **Work item** where its
**Experts** can work with repository files and processes. A **Sandbox** has
its own lifecycle, and cleanup can continue after the **Work item** closes.

**Sandbox template**:
The configuration of the execution environment for a **Sandbox**.

**Sandbox template ID**:
The stable identity of one **Sandbox template** throughout its lifetime.
A replacement with the same name has a different **Sandbox template ID**.

**Archived sandbox template**:
A **Sandbox template** that has disappeared from the deployment.
Its identity remains available for existing assignments.

**Agent**:
A deployed participant with a set of capabilities. An **Agent** can belong to
several **Agent teams** or none.

**Agent ID**:
The stable identity of one **Agent** throughout its lifetime. A replacement
that reuses the same name has a different **Agent ID**.

**Agent catalogue**:
The **Workspace**’s inventory of **Agents**, their capabilities and the
resources they use, including **Harnesses** and tools.

**Archived Agent**:
An **Agent** that has disappeared from the deployment. Its identity and
last known details remain available for historical **Team assignments**.

**Harness**:
The runtime that executes an **Agent** and determines which capabilities
it can use.

**Foreman**:
The **Agent** an **Agent team** designates to coordinate a **Work item**.
This Agent serves as the **User**’s point of contact through its **Conversation**.

**Agent team**:
A group of **Experts** with one member designated as **Foreman**. A team can
consist of the Foreman alone.

**Archived Agent team**:
An **Agent team** retained after archival, unavailable for new **Repository assignments**.

**Repository catalogue**:
The **Workspace**'s inventory of repositories discovered through the GitHub App installation.

**Repository ID**:
The stable GitHub identity of a repository. A change to its name does not change this ID.

**Repository assignment**:
The selection of an **Agent team** and a **Sandbox template** for a repository's new **Work items**.
A repository can select one of each, and several repositories can share them.

**Expert**:
An **Agent** on an **Agent team**. The **Foreman** delegates to
other experts on the team.
An **Expert** can participate in several **Work items** with independent **Conversations**.

**Expert ID**:
The deployed name used to address an **Expert** within an **Agent team**.
The same name can refer to different **Agents** over time.

**Team assignment** is the **Agent team** selected for one **Work item** at creation.
It preserves the team’s identity and membership for the lifetime of that item.

**Expert assignment** records the **Agent ID** of one member of a
**Team assignment** and whether that member is the **Foreman**.
Each **Expert assignment** can have one **Conversation**, created when needed.

**Conversation binding**:
The link a **Work item** owns between an **Expert assignment** and its **Context**.
Once established, the link is exclusive to that assignment and remains unchanged
after completion or cancellation.

**Work item participant**:
The **Foreman** or an expert whose **Context** is linked to a **Work item**. Participants
remain part of the **Work item**’s history after completion or cancellation.

**Platform expert**

The specialist the foreman consults for infrastructure and observability investigations. It reports evidence and findings from the question and context the foreman supplies.
