# Multi-step processes

[Back to common patterns](../README.md)

Use this pattern when work has dependent steps that can succeed or fail independently. Model the business process as states and transitions. For each transition, identify who owns it, what gets committed, and which recovery action applies when the next step fails.

## Key solutions

1. **Start with the transaction boundary.** If one service and database own all required writes, use a local transaction with the isolation the invariants require. For a process that spans owners or waits on external work, persist the workflow ID, current state, completed steps, and deadlines. Workers can advance the workflow with conditional transitions so a duplicate or late message cannot move it backwards.
2. **Choose how to coordinate steps.** With orchestration, a coordinator explicitly issues commands and tracks results. It owns workflow progress, while each service owns its local data and invariants. With choreography, services react to business events and emit outcomes. That keeps decisions near the event handlers, and debugging requires enough shared traces and identifiers to reconstruct the path. Use a durable workflow engine when timeouts, callbacks, branches, and recovery would otherwise require substantial scheduling logic. [Azure Architecture Center on sagas](https://learn.microsoft.com/en-us/azure/architecture/patterns/saga) · [Temporal Workflows](https://docs.temporal.io/workflows)
3. **Publish transitions reliably.** When a local transaction needs to send an event, commit the state change and the outbox row together. A relay sends the event and may send it again after a crash. Scope deduplication to a message ID or a stable workflow-step key. Record completed effects atomically where possible, and carry a correlation ID across the workflow. [AWS transactional outbox pattern](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html)
4. **Plan forward recovery and compensation.** Retry transient failures within a deadline. For an ambiguous outcome, query the owning service or repeat the operation with the same idempotency key. In a saga, a permanent failure can trigger business-specific actions such as releasing a reservation or refunding a charge. Compensation is new work with its own retry policy. For an irreversible step, define how to finish forward or escalate for manual resolution.

## Key trade-offs

| Decision | Benefit | Cost or failure mode |
| --- | --- | --- |
| Local transaction | Atomic commit within one database boundary | Long transactions hold resources. External service calls can outlive the transaction. |
| Orchestrated saga | Explicit state, deadlines, and recovery paths | The coordinator's workflow definitions and version changes require care. |
| Choreographed saga | Each participant reacts to events using its own rules | The overall path and recovery can be harder to trace as participants grow. |
| Durable workflow engine | Built-in timers, persisted history, and recovery primitives | Requires learning the engine's execution model and keeping in-flight workflows compatible. |
| Compensating action | Resolves many cross-service partial successes | Intermediate states can be visible. Side effects such as sending an email can be irreversible. |

## Worked example

An order workflow reserves stock, captures payment, then asks fulfillment to prepare dispatch. The order exposes a pending status while the workflow is active. The coordinator records payment and fulfillment IDs and uses a stable key for each command. It finalizes the order after receiving a confirmed dispatch outcome.

| Step | Durable outcome | Failure or recovery rule |
| --- | --- | --- |
| Reserve stock | Reservation ID and expiry | Stop if stock is unavailable. If the reservation can expire before dispatch, extend it or revalidate it before handoff. |
| Capture payment | Payment ID and capture result | A timeout is ambiguous. Look up the capture by a known merchant reference or retry with the same capture key before deciding whether to release stock or refund. |
| Confirm dispatch | Shipment ID and dispatch status | Recover an ambiguous dispatch before compensating. If dispatch permanently fails and no shipment left, refund payment and release stock. Once dispatched, follow a return or other forward recovery process. |

If a worker dies after capturing payment, the replacement resolves the same capture operation and records its outcome without starting another charge. If a refund remains unresolved after its retry deadline, the workflow moves to a visible `NEEDS_REVIEW` state. Monitor workflow age by state, deadline breaches, and the number of compensations awaiting completion.

## Current state and event history

For `order-123`, a current-state view might show `order_status=SHIPPED` and `email_status=SENT`. The order API can serve that view directly. Keeping separate fields lets an email retry leave the shipped order in the correct state.

| View | What it answers | Example |
| --- | --- | --- |
| Current order state | What should the order API show now? | `SHIPPED`, with a shipment ID and notification status |
| Business event history | Which business facts explain that state? | `OrderPlaced` → `InventoryReserved` → `PaymentCaptured` → `LabelCreated` → `OrderPicked` → `DispatchConfirmed` → `EmailSent` |
| Workflow execution history | Where did the orchestration wait, retry, or take a branch? | Payment attempt timed out, reconciliation found the charge, warehouse confirmation arrived |

In an event-sourced order service, the business events are the authoritative record and a projection builds the current-state view. You can also store a current order row and record business events for audit or integration. Choose the business record based on the queries, ownership, and retention the order system needs. Temporal's Go walkthrough shows how execution history can replay workflow decisions. Step Functions Standard exposes its execution history for inspecting state transitions and failures. [Temporal Event History in Go](https://docs.temporal.io/encyclopedia/event-history/event-history-go) · [Step Functions workflow types and history](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html)

## Temporal and AWS Step Functions

### Temporal

Temporal runs orchestration as code. In Go, write a **Workflow** for decisions, branching, and durable waits. Put external work such as charging a card or creating a shipping label in **Activities**. Run workers that poll a task queue and execute both kinds of code. The Temporal service records workflow progress and schedules tasks. [Temporal Go quickstart](https://learn.temporal.io/getting_started/go/first_program_in_go/)

After a worker restarts, Temporal can replay the deterministic Workflow against its event history and reuse Activity results that were recorded. If a charge succeeded and the Activity's completion never reached Temporal, an Activity retry can call the payment service again. Use the same business operation key, such as `order-123:capture`, on every attempt. Use a Signal to receive warehouse confirmation and a durable timer to enforce the deadline. [Temporal Event History in Go](https://docs.temporal.io/encyclopedia/event-history/event-history-go) · [Temporal Activity idempotency](https://docs.temporal.io/activity-definition)

### AWS Step Functions

Step Functions runs a managed state machine defined in **Amazon States Language (ASL)**. A `Task` calls a Lambda function or supported AWS service integration. A `Choice` branches on a known result, and `Wait` pauses for a time. `Retry` handles named transient errors, while `Catch` routes failures to reconciliation, compensation, or review. In a JSONPath state machine, use `ResultPath` to keep the order ID and earlier results such as `$.reservation` and `$.payment` available to later states. [Step Functions error handling](https://docs.aws.amazon.com/step-functions/latest/dg/concepts-error-handling.html) · [Step Functions ResultPath](https://docs.aws.amazon.com/step-functions/latest/dg/input-output-resultpath.html)

Use **Standard** for this order flow. It persists progress between states and supports waiting for a warehouse callback through a supported `.waitForTaskToken` integration. The callback handler returns the token with `SendTaskSuccess` or `SendTaskFailure`. Give the wait a deadline and reconcile an overdue dispatch before compensating. **Express** fits short, high-volume workflows up to five minutes using request-response integrations. [Workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html) · [Callback tasks](https://docs.aws.amazon.com/step-functions/latest/dg/connect-to-resource.html#connect-wait-token)

An explicit retry or redrive of an eligible failed Standard execution can run a task again. Keep a stable key for each logical operation, such as `order-123:capture`, `order-123:refund`, and `order-123:release`. [Step Functions redrive behavior](https://docs.aws.amazon.com/step-functions/latest/dg/redrive-executions.html)

### Model one order in both

Reserve inventory before capturing payment so an out-of-stock order stops before a charge. Use the same state diagram and failure rules for both engines.

```mermaid
flowchart TD
    R[Reserve stock] --> P[Capture payment]
    P -->|Approved| L[Create shipping label]
    P -->|Declined| X[Release stock]
    P -->|Uncertain outcome| C[Reconcile payment]
    C -->|Charge confirmed| L
    C -->|Decline confirmed| X
    C -->|Still unresolved| M[Needs review]
    L --> W[Wait for dispatch confirmation]
    W -->|Shipment confirmed| E[Record shipped]
    W -->|Fulfillment cancelled| F[Refund and release stock]
    W -->|Outcome uncertain| D[Reconcile dispatch]
    D -->|Shipment confirmed| E
    D -->|Fulfillment cancelled| F
    D -->|Still unresolved| M
    E --> N[Send email]
```

| Design decision | Temporal | Step Functions Standard |
| --- | --- | --- |
| Execute inventory and payment operations | `workflow.ExecuteActivity` with an Activity timeout and retry policy | `Task` states with timeouts and an explicit `Retry` policy |
| Wait for the warehouse | Wait for a Signal until a durable timer expires | Use a callback `Task` with a task token and timeout |
| Decide what follows an uncertain charge | Workflow code schedules a reconciliation Activity and branches on the result | A `Catch` leads to a reconciliation `Task` and a `Choice` |
| Recover a confirmed pre-dispatch failure | Invoke refund and release Activities with their own operation keys | Route to refund and release `Task` states using the recorded IDs |
| Operate and change the workflow | Deploy Go workers and test changes for replay compatibility | Deploy ASL definitions and inspect execution graphs and state inputs and outputs |

In a design interview, choose **Temporal** when the team wants to express the workflow in Go or another supported language and run its own workers. Choose **Step Functions Standard** when AWS integrations and a managed state machine fit the design. Explain what the engine persists, where payment and inventory state live, and how the design recovers a charge whose response never arrived.

### Practice and verify

1. **Temporal in Go.** Follow the first-app tutorial to run the local development server and sample worker. Then use fake inventory, payment, and warehouse operations for your order. After the UI shows the capture Activity completed, stop the worker while the order is waiting for dispatch. Send the warehouse Signal, restart the worker, and inspect the history. Verify the order resumes with the recorded payment result. [Run your first Temporal Go application](https://learn.temporal.io/getting_started/go/first_program_in_go/) · [Temporal Go testing guide](https://docs.temporal.io/develop/go/best-practices/testing-suite)
2. **Step Functions in Workflow Studio.** Run the Hello World walkthrough through its first execution and compare the Design and Code views. Sketch the same order graph. First use `Pass`, `Choice`, and `Wait` to model outcomes. Then use the TestState API's mock results and errors to test individual `Task` states and error branches without invoking the downstream service. To observe a real callback wait, run a Standard execution with a stub warehouse handler and inspect its history before and after the callback. [Workflow Studio tutorial](https://docs.aws.amazon.com/step-functions/latest/dg/getting-started.html) · [TestState mocks](https://docs.aws.amazon.com/step-functions/latest/dg/test-state-isolation.html)
3. **Give both designs the same failure tests.** Make the fake payment ledger record a charge, then simulate a lost response. Retry or reconcile with `order-123:capture` and verify the ledger contains one charge. Next, inject a confirmed failure before dispatch and verify one refund and stock release. Finally, fail email delivery after dispatch and verify that the shipment remains recorded while notification retries separately. Compare the order state and execution history after each run.

## Key discussion questions

- Which invariants require atomic enforcement, and which can tolerate visible intermediate states?
- Which system owns each transition? How do you reject stale events and deduplicate commands?
- Which errors are transient, ambiguous, or terminal? How do you distinguish them after a timeout?
- What is the first irreversible effect? Which steps can be compensated, and what happens if compensation fails?
- How will in-flight instances continue when workflow code, step payloads, or deadlines change?

## Recommended videos

Approximate views from public listings checked on 9 December 2026.

- **Compare two-phase commit and sagas.** Covers blocking during failures, orchestration and choreography, compensation, and the transactional outbox. Hello Interview, about 325K views. [Distributed Transactions Explained: 2 Phase Commit vs Saga Pattern](https://www.youtube.com/watch?v=DOFflggE_0Q)
- **Compensation in practice.** Caitie McCaffrey walks through breaking a business process into local transactions and compensating for partial success. GOTO Conferences, about 214K views. [Applying the Saga Pattern](https://www.youtube.com/watch?v=xDuwrtwYHu8)
- **Build a durable payment workflow.** The demo shows how Temporal separates workflow logic from activities and resumes work after an interruption. Stripe Developers, about 183K views. [Integrating Temporal to manage your payment workflows](https://www.youtube.com/watch?v=2HoRDOgo6xM)

## Further reading

- Review how an orchestrator can wait for a background job or a callback. [AWS Step Functions integration patterns](https://docs.aws.amazon.com/step-functions/latest/dg/connect-to-resource.html)
- For worker leases and queue sizing, see [Long-running tasks](../long_running_tasks/README.md).
