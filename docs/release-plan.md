# ExamSim Release Plan

These versions are planned milestones. Releases are tagged once their completion criteria are met.

| Version | Milestone | Scope | Completion criteria |
| --- | --- | --- | --- |
| `v0.1.0` | Exam simulation | PDF import with OCR when needed, editable exam drafts, configurable timed attempts, autosave, submission at expiry, and basic results review. Supports multiple-choice and short typed answers. Includes the [Examplify preset](exam-presets/examplify.md) with an optional basic calculator and one optional PDF reference sheet per exam. | A student can import and correct a paper, configure and complete a timed attempt, and retrieve saved responses. Verify import failure and retry, page reload, connection loss, and expiry. |
| `v0.2.0` | Course materials and cited explanations | Upload and organize course materials, link selected documents to an exam, and request explanations and ask short follow-up questions about a submitted question. Explanations cite documents and pages. | Verify that retrieval uses only authorized materials linked to the exam, citations point to the correct pages, and explanations flag insufficient evidence. |
| Later `v0.x.0` | Improvements | Additional exam layouts and tools based on student feedback, observed usage, and implementation effort. | Each release defines its scope and verification criteria before implementation. |
| `v1.0.0` | First stable release | A supported release of the core exam and review experience. | Core workflows pass regression tests, deployment and rollback are verified, and the supported features and limitations are documented. |

## First Development Milestone

Verify one complete exam flow locally. Upload a PDF, review the extracted questions, take a timed attempt, and retrieve the saved results. Use what we learn from that milestone to set the v0.1.0 release date.

## Versioning

- Use `vMAJOR.MINOR.PATCH` tags on GitHub and include release notes describing what changed and any upgrade steps.
- During early development, use minor versions for feature milestones and patch versions for compatible fixes. For example, use `v0.1.1` for a fix to the exam simulation release.
- From `v1.0.0` onward, use major versions for breaking changes to supported interfaces, minor versions for backward-compatible features, and patch versions for backward-compatible fixes.

[Project description](project-description.md) · [System design](system-design.md)
