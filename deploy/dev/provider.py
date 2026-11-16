"""Credential-free development responses. Not a model or an accuracy benchmark."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import re

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get('Content-Length', '0'))
        if length > 12 * 1024 * 1024:
            self.send_error(413)
            return
        data = json.loads(self.rfile.read(length))
        if '/ai/run/' in self.path:
            result = {'success': True, 'result': {'text': 'This is a development answer.', 'transcription_info': {'language': 'en'}}}
        else:
            messages = data.get('messages', [])
            system = messages[0]['content']
            try:
                task = json.loads(messages[1]['content'])
            except (ValueError, IndexError):
                task = {}
            if system.startswith('You write one'):
                primary = task.get('primary', {})
                key = primary.get('key', 'development')
                answer = ' '.join(primary.get('statement', 'This is a development answer.').split()[:100])
                response = {'qtype': task.get('requested_qtype') if task.get('requested_qtype') in ('explain', 'apply', 'compare', 'troubleshoot') else 'explain', 'question_text': 'Explain the main idea and one supporting detail.', 'expected_answer': answer, 'est_answer_seconds': 30, 'rubric': [{'id': 'p1', 'text': 'Explain the source idea.', 'weight': 1, 'required': True, 'concept_key': key}, {'id': 'p2', 'text': 'Detail: Explain a supporting detail.', 'weight': 1, 'required': True, 'concept_key': key}]}
            elif system.startswith('You are a rigorous'):
                response = {'points': [{'id': p['id'], 'verdict': 'miss', 'evidence': '', 'note': 'Development fixture; no actual grading.'} for p in [{'id': value} for value in re.findall(r'- ID: (\S+) \|', messages[1]['content'])]], 'contradictions': [], 'judge_confidence': 1, 'feedback_spoken': 'Development fixture only. No real grading was performed.'}
            else:
                match = re.search(r'<note>\n(.*?)\n</note>', messages[1]['content'], re.S)
                document = match.group(1) if match else ''
                if not isinstance(document, str):
                    document = str(document)
                response = {'concepts': [{'key': 'development', 'title': 'Development concept', 'statement': ' '.join(document.split()[:200]) or 'This is a development concept.', 'kind': 'fact', 'importance': 'core', 'key_terms': [], 'anchors': []}]}
            result = {'model': data.get('model', 'development'), 'choices': [{'message': {'content': json.dumps(response)}, 'finish_reason': 'stop'}], 'usage': {'prompt_tokens': 10, 'completion_tokens': 10, 'neurons': 1}}
        body = json.dumps(result).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass

if __name__ == '__main__':
    ThreadingHTTPServer(('0.0.0.0', 9080), Handler).serve_forever()
