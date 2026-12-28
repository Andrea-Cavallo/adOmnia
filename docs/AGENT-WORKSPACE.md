# Agent Workspace

Run several coding agents on one project, each in its own terminal, and follow what they do in the adOmnia
modules. A named session brings back agents, open requests, filters and history after a restart.

## Example: a payment that times out

The project is a Go service with `POST /payments`, which writes a row in PostgreSQL and publishes an event
on Kafka.

### 1. First start

On a new installation adOmnia opens the MCP guide. It lists the clients it finds, shows the change to each
configuration file, keeps a copy and checks the connection. Open it again from *Settings › Agents (MCP) ›
Set up MCP…*. Details: [MCP](MCP.md).

### 2. Project and session

1. Open **Agents** and choose **New project**, then the folder of the service.
2. Rename the first session, for example `Timeout POST /payments`, with **Save as** in the toolbar.
3. With **Links**, attach the collections, environments, brokers and databases of the project.

### 3. Agents

**New agent** asks for name, CLI, model, folder and permissions. Local models come from the servers running
on this computer; a model without tools is reported before it starts.

| Permission | What the agent may do |
| --- | --- |
| Read-only | Read files and results |
| Write | Edit files in its folder; every command asks first |
| Full access | Edit and run commands without asking, for the chosen time. **Revoke** ends it at once |
| The CLI's own permissions | adOmnia cannot enforce a profile on this CLI: its own settings apply |

Sending API requests and publishing to Kafka are separate switches. Database access is always read-only.
Changing folder, or reopening the session, goes back to read-only.

### 4. Let an agent read the database

An agent sees only the connections you share with the project: in **Database Studio › Connection settings**
set the project folder. An empty field keeps the connection personal.

### 5. Follow the operation

Set **Follow** to *tab* or *window*. Ask the agent to send the payment with an `X-Correlation-ID`, then to
look for the same value in the Kafka topic and in the table. The list shows each step in order: the source
file, the request, the event and the query. Opening a step shows it in its module and sends nothing again.

### 6. Two agents on one file

`workspace_write_file` refuses to write over a file that changed after the agent read it. The agent gets the
difference and must read the file again. The editing tools built into a CLI follow the rules of that CLI.

### 7. Full screen and windows

**F11** shows all terminals in full screen; the button of an agent shows only its own. The shortcut can be
changed in the toolbar. A terminal can move to its own window and back. The process keeps running.

### 8. Restart

The session is saved by itself. After a restart choose **Continue** or open the session from the list: tabs,
filters and history come back. No agent, request or query starts until you ask for it. A missing folder or
environment is listed so that you can link it again.

## Limits

- Code Studio files come back only when their project is already open in Code Studio.
- Passwords and tokens are not stored in a session.
- Commands and files a CLI uses directly appear in its terminal, not in the followed operations.

## Local models

- An OpenCode agent on a local server talks only to that server: other providers, conversation titles and the skills installed for other CLIs are left out, so it also works with the network off.
- Give the server at least 32K tokens of context, better 64K (Ollama: `OLLAMA_CONTEXT_LENGTH=65536`). If the CLI says that the prompt is longer than the context, raise it or remove agents and skills from your OpenCode configuration.

## Modules in their own window

What an agent prepares for a module (a Kafka connection, a request, a database) appears in the window that shows that module, detached or not.
