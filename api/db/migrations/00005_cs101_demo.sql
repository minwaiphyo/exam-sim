-- +goose Up
-- CS101 content from web/src/exam/fixtures.ts. The exam ID is reserved for this demo.
-- Seed the published content only when the demo exam is first inserted.
WITH inserted_exam AS (
    INSERT INTO exams (id, title, course, description, is_demo)
    VALUES ('00000000-0000-4000-8000-000000000101', 'Introduction to Computer Science', 'CS101', 'CS101 · Practice assessment', true)
    ON CONFLICT (id) DO NOTHING
    RETURNING id
), question_data (position, type, prompt, content, model_answer, explanation) AS (
    VALUES
        (1, 'multiple_choice', 'Which of the following best describes the worst-case time complexity of binary search?', '{"topic":"Algorithms & complexity","context":"A sorted array contains 1,024 unique integers. A binary search algorithm is used to find a target value in the array."}'::jsonb, NULL, 'Binary search halves the remaining search space on each step, giving O(log n) worst-case time.'),
        (2, 'short_answer', 'Explain why binary search requires its input to be sorted. Answer in two or three sentences.', '{"topic":"Algorithms & complexity"}'::jsonb, 'Sorting lets each comparison determine which half cannot contain the target. Without ordering, that half cannot safely be discarded.', NULL),
        (3, 'multiple_choice', 'Which data structure follows the last-in, first-out (LIFO) principle?', '{"topic":"Data structures"}'::jsonb, NULL, 'A stack removes the most recently added item first.'),
        (4, 'short_answer', 'A file is 12 megabytes in size. Assuming 1 megabyte is 1,000,000 bytes, how many bytes does the file contain? Show your calculation.', '{"topic":"Computer systems"}'::jsonb, '12 × 1,000,000 = 12,000,000 bytes.', NULL),
        (5, 'multiple_choice', 'Which component should validate an exam deadline before accepting a saved answer?', '{"topic":"Web architecture","context":"Use the following diagram to answer the question.","image":"/mock/request-flow.svg","imageAlt":"A browser sends an HTTP request to an API, which reads and writes a database."}'::jsonb, NULL, 'The API must enforce the deadline before committing an answer. A browser timer alone cannot enforce it.'),
        (6, 'multiple_choice', 'What is the primary purpose of a database transaction?', '{"topic":"Databases"}'::jsonb, NULL, 'A transaction groups operations so they commit together or are rolled back together.'),
        (7, 'short_answer', 'Describe one practical use of a queue and explain why first-in, first-out ordering is useful in that situation.', '{"topic":"Data structures"}'::jsonb, 'For example, a print queue processes jobs in arrival order, so earlier jobs are served first.', NULL),
        (8, 'multiple_choice', 'Which of these is volatile memory, losing its contents when power is removed?', '{"topic":"Computer systems"}'::jsonb, NULL, 'RAM is volatile and requires power to retain its contents.'),
        (9, 'multiple_choice', 'Which protocol is commonly used to securely transfer web content?', '{"topic":"Networking"}'::jsonb, NULL, 'HTTPS uses TLS to protect HTTP traffic in transit.'),
        (10, 'short_answer', 'A student loses their internet connection during an exam. Explain the difference between an answer saved on their device and an answer confirmed by the server.', '{"topic":"Web architecture"}'::jsonb, 'A device-only answer has not been acknowledged by the server. It must sync before the deadline to count as a committed response.', NULL)
), inserted_questions AS (
    INSERT INTO questions (exam_id, position, type, prompt, content, model_answer, explanation)
    SELECT exam.id, data.position, data.type, data.prompt, data.content, data.model_answer, data.explanation
    FROM inserted_exam AS exam CROSS JOIN question_data AS data
    RETURNING id, position
), choice_data (question_position, position, label, content, is_correct) AS (
    VALUES
        (1, 1, 'A', 'O(1) — constant time', false),
        (1, 2, 'B', 'O(log n) — logarithmic time', true),
        (1, 3, 'C', 'O(n) — linear time', false),
        (1, 4, 'D', 'O(n²) — quadratic time', false),
        (3, 1, 'A', 'Queue', false),
        (3, 2, 'B', 'Stack', true),
        (3, 3, 'C', 'Linked list', false),
        (3, 4, 'D', 'Hash table', false),
        (5, 1, 'A', 'Only the browser timer', false),
        (5, 2, 'B', 'The API', true),
        (5, 3, 'C', 'The CSS stylesheet', false),
        (5, 4, 'D', 'The PDF viewer', false),
        (6, 1, 'A', 'To make every query run in constant time', false),
        (6, 2, 'B', 'To group operations into one reliable unit of work', true),
        (6, 3, 'C', 'To replace all application validation', false),
        (6, 4, 'D', 'To store files in the browser cache', false),
        (8, 1, 'A', 'Solid-state drive (SSD)', false),
        (8, 2, 'B', 'Read-only memory (ROM)', false),
        (8, 3, 'C', 'Random-access memory (RAM)', true),
        (8, 4, 'D', 'Optical disc', false),
        (9, 1, 'A', 'HTTPS', true),
        (9, 2, 'B', 'FTP', false),
        (9, 3, 'C', 'SMTP', false),
        (9, 4, 'D', 'DHCP', false)
)
INSERT INTO question_choices (question_id, position, label, content, is_correct)
SELECT question.id, choice.position, choice.label, choice.content, choice.is_correct
FROM choice_data AS choice
JOIN inserted_questions AS question ON question.position = choice.question_position;
