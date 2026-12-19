// Example: Node OpenAI SDK through AI Gateway
// npm install openai
import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "http://127.0.0.1:8080/v1",
  apiKey: process.env.AI_GATEWAY_API_KEY || "YOUR_PROJECT_API_KEY",
});

const resp = await client.chat.completions.create({
  model: "mock",
  messages: [{ role: "user", content: "Hello from Node" }],
});

console.log(resp.choices[0].message?.content);
