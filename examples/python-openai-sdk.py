# Example: Python OpenAI SDK through AI Gateway
# pip install openai
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:8080/v1",
    api_key="YOUR_PROJECT_API_KEY",
)

resp = client.chat.completions.create(
    model="mock",
    messages=[{"role": "user", "content": "Hello from Python"}],
)
print(resp.choices[0].message.content)
