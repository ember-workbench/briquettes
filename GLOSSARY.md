# Briquettes

Briquettes coordinates specialist work through a foreman and a shared work item.

## Language

**Operator**:
A person authorized to use the **Operator workspace**. Their identity provides
attribution for their workspace actions.

**Operator workspace**:
The shared set of **Conversations** and **Work items** through which **Operators**
direct and monitor work in one Briquettes deployment.

**Context**:
The continuity shared by related **Tasks** and **Messages**, identified by a
context ID. It does not require a separate client-managed resource.

**Conversation**:
User-facing wording for related interactions in a **Context**, not a separate
execution or identity.

**Task**:
An execution within a **Context**, with its own identity, lifecycle,
history and artifacts. A task can pause for input and contain multiple exchanges.
_Avoid_: Conversation message (for the execution as a whole)

**Message**:
A user- or agent-authored exchange within a **Context** or **Task**,
distinct from the execution itself.

**Work item**:
The shared goal that coordinates **Expert assignments**, related **Tasks** and delivery.

**Foreman**:
The agent that coordinates a **Work item** and serves as the **Operator**’s point of
contact through its **Conversation**.

**Agent team**:
A **Foreman** and the experts available to that foreman for delegation. An agent team
can consist of the foreman alone.

**Expert**:
An agent on an **Agent team** that the **Foreman** can ask to contribute to a
**Work item**.

**Expert ID**:
The name that identifies an **Expert** within its **Agent team** for delegation.

**Expert assignment**:
A request from the **Foreman** for an **Expert** to contribute to a **Work item**. An
assignment can exist before the expert has a **Context** for that work item.

**Work item participant**:
The **Foreman** or an expert whose **Context** is linked to a **Work item**. Participants
remain part of the **Work item**’s history after completion or cancellation.

**Platform expert**

The specialist the foreman consults for infrastructure and observability investigations. It reports evidence and findings from the question and context the foreman supplies.
