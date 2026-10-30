# Execution observation ordering

Addresses the [workflow activity ordering issue](https://service-21.example.invalid/boards/3220b3c1-e940-44ac-bc6f-5fe61dc00d16/issues/f9179e95-154e-4825-9949-10e97db1b7e7).

The execution detail query returns collected Temporal instances in their original
`started_at` order, with Temporal execution correlation ID as a deterministic tie
breaker. Visits remain grouped by Temporal instance and follow the recorded execution journey, including loops.

For completed executions, the selected Temporal `execution.completed` event's
`payload.result.visits` array supplies visit order. This preserves chronology
even when individual activity records are missing. Otherwise, a visit's earliest
selected Temporal event supplies its position through the source record's
original event sequence. Activity attempts use the earliest Temporal event for
their activity, followed by the numeric attempt number. Numeric visit numbers
also provide a deterministic fallback; visit 10 follows visit 9.

Only the selected processing generation contributes evidence. Ingestion order,
publication cursors, and the latest projection sequence do not determine journey
order. Reprocessing and delayed arrival of older events therefore preserve the
original journey as evidence becomes available.

This is a read-time correction over existing normalized events and projections.
Already-recorded executions benefit without a migration, recollection, or reprocessing
when their selected events contain this evidence. If source records were never
successfully normalized, processing or reprocessing those retained records is
needed first. When both the completed result and Temporal activity evidence
are absent, the original cross-step journey cannot be recovered: those visits
sort after evidenced visits, by numeric visit and step ID. Executions without a
recorded start time sort after those with a start time, by execution ID.
