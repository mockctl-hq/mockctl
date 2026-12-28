from http.server import HTTPServer, BaseHTTPRequestHandler
import sys

class WebhookHandler(BaseHTTPRequestHandler):
    def do_POST(self):
        content_len = int(self.headers.get('Content-Length', 0))
        body = self.rfile.read(content_len).decode('utf-8')
        sig = self.headers.get('X-Hub-Signature-256', '')
        secret = self.headers.get('X-Webhook-Secret', '')
        event = self.headers.get('X-Mockctl-Event', '')
        print(f"WEBHOOK_RECEIVED event={event} sig={sig} secret={secret} body={body}", flush=True)
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(b'{"received": true}')

    def log_message(self, format, *args):
        return

if __name__ == '__main__':
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8999
    server = HTTPServer(('127.0.0.1', port), WebhookHandler)
    server.serve_forever()
