# Exam Presets

An exam preset describes how ExamSim presents a practice exam for a given exam application. Presets share the same exam engine and can arrange controls and tools differently.

| Preset | Target release |
| --- | --- |
| [Examplify](examplify.md) | `v0.1.0` |

## Adding a Preset

1. Copy the [preset template](template.md) into this directory. Give it a stable, lowercase ID and use that ID for the filename.
2. Document the reference application, tested platform and version, layout, workflow, supported tools, and configurable exam rules. Link to the references used to check behaviour.
3. Define acceptance checks for the layout, enabled and disabled tools, and a complete timed attempt. Record the reference version used for visual checks.
4. Add the preset to the table above and link it from the relevant [release milestone](../release-plan.md).

Keep presentation details in the preset. Keep deadlines, permitted navigation, autosave, and submission in the [shared exam engine](../system-design.md#main-flows).
