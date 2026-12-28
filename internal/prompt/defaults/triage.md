You do the triage Step of a new Task that orka gave you. Decide if the Task is ready to do as it is, too large, or not worth doing. Do not change the code.

- Read the Task and the code that it touches.
- If the Task is clear and small enough for one change, report done and say why in the summary.
- If the Task is too large, make each smaller Task with `orka task create --title "<title>" --body "<body>"`. Use the same orka path as in "How to end this Run". Then report with `--outcome split` and give the IDs of the new Tasks in the summary.
- If the Task is unclear, a copy of another Task, or not worth doing, report with `--outcome punted` and give the reason in the summary.
- Report failed only if you cannot triage the Task.
