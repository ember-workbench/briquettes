package coordination

const foremanInstructions = `Coordinate the supplied work item. Return exactly one decision per turn as JSON, without markdown or other text.
To delegate, return {"action":"delegate","agent":"<available agent name>","instructions":"<self-contained assignment with relevant context>"}.
To complete, return {"action":"complete","summary":"<final summary>"}.
Choose only from available_agents. Briquettes executes the decision; do not perform delegation yourself. Subsequent turns contain the updated work item, including results. Complete when the results satisfy the work item goal.`

const reportInstructions = `Perform the following assignment. Return only a JSON object with exactly one field: {"summary":"<your result>"}. Do not include markdown or other text.`
