# Examplify Preset

| Field | Value |
| --- | --- |
| Preset ID | `examplify` |
| Target release | `v0.1.0` |
| Reference | Examplify desktop exam-taking experience |

## Layout and Appearance

Match the placement and order of the supported navigation buttons, question and answer area, and exam tools in the reference screen. Match the colour palette and typography with minimal variation and keep the remaining styling and interactions similar.

The layout follows the exam settings for the current attempt. For example, show the basic calculator in the Tool Kit only when the exam enables it. [ExamSoft basic calculator guide](https://support.examsoft.com/hc/en-us/articles/11167186200205-Examplify-Use-the-Basic-Calculator-During-an-Assessment)

## Exam Workflow

1. Start a timed attempt using the imported and reviewed question paper.
2. Answer questions and move through them using the navigation permitted by the exam. Use the question list when the settings permit it.
3. Open and close the calculator from the Tool Kit when enabled. Open the reference sheet when the exam includes one.
4. Submit the attempt or let it submit automatically at expiry. Review the saved responses after submission.

The [shared exam engine](../system-design.md#main-flows) owns the deadline, navigation restrictions, saved answers, and submission. [ExamSoft exam-taking guide](https://support.examsoft.com/hc/en-us/articles/11167472754445-Examplify-Exam-Taking-Features-and-Options-Windows-Mac-iPad)

## Exam Settings and Tools

| Setting or tool | `v0.1.0` support | How it behaves |
| --- | --- | --- |
| Exam duration | Configurable per exam | The timer reflects the attempt's deadline. Expiry submits the attempt. |
| Backward navigation | Configurable per exam | Forward-only attempts prevent returning to earlier questions. |
| Basic calculator | Configurable per exam | Open it from the Tool Kit when enabled. |
| Reference sheet | One optional PDF per exam | Open it in a read-only viewer at any point during the timed attempt. |
| Scientific and graphing calculators | Outside this release | The calculator scope for `v0.1.0` is basic only. |
| Spreadsheet | Outside this release | The spreadsheet tool is unavailable during a timed attempt. |

## Acceptance Checks

- Compare the question screen and the open Tool Kit against the desktop reference. Check control placement, order, colours, and typography.
- Complete a timed attempt with backward navigation enabled and another with forward-only navigation. Verify both the controls and the enforced rules.
- Verify that the basic calculator opens and closes from the Tool Kit and is unavailable when disabled.
- Verify that an attached reference sheet opens in a read-only viewer throughout the attempt. The timer continues to run while it is open.
- Verify that a reload restores saved answers, the timer reflects the original deadline, and a submission or expiry ends the attempt.
- Disconnect during an attempt and verify that pending answers are marked as saved on the device. Reconnect before expiry and verify that the answers sync. Repeat with a reconnect after expiry and verify that the submitted attempt contains the last answers saved on the server.

[Preset index](README.md) · [Release plan](../release-plan.md)
