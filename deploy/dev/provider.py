"""Deterministic development responses for the Workers AI and learning adapters."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import re


def question(key, source, requested="auto"):
    return {
        "qtype": "explain" if requested == "auto" else requested,
        "question_text": "What is the main idea and one supporting detail?",
        "expected_answer": " ".join(source.split()[:80]),
        "est_answer_seconds": 30,
        "rubric": [
            {"id": "p1", "text": "Main idea: Explain the central point.", "weight": 1, "required": True, "concept_key": key},
            {"id": "p2", "text": "Detail: Give a supporting detail.", "weight": 1, "required": True, "concept_key": key},
        ],
    }


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        if length > 48 * 1024 * 1024:
            self.send_error(413)
            return
        data = json.loads(self.rfile.read(length))
        if "/ai/run/" in self.path:
            result = {"success": True, "result": {"text": "This is a development answer.", "transcription_info": {"language": "en", "duration": 3}}}
        elif data["task"] == "generate_questions":
            task = json.loads(data["prompt"])
            primary = task["primary"]
            result = question(primary["key"], primary["statement"], task["requested_qtype"])
        elif data["task"] == "evaluate_attempt":
            point_ids = re.findall(r"- ID: (\S+) \|", data["prompt"])
            result = {
                "points": [{"id": p, "verdict": "miss", "evidence": "", "note": "Development fixture."} for p in point_ids],
                "contradictions": [], "judge_confidence": 1, "feedback_spoken": "The development fixture graded your answer.",
            }
        elif data["task"] == "extract_note":
            match = re.search(r"<note>\n(.*?)\n</note>", data["prompt"], re.S)
            source = " ".join((match[1] if match else "").split()[:120]) or "This is a development concept."
            concept = {"key": "development", "title": "Development concept", "statement": source,
                       "kind": "fact", "importance": "core", "key_terms": [], "anchors": []}
            result = {"concepts": [concept]}
        else:
            self.send_error(400)
            return
        payload = json.dumps(result).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 9080), Handler).serve_forever()
