The agents work with your own API key: from Anthropic, for Claude models, or from OpenAI, for GPT models. That company bills you for what they use; Melechet AI does not pay for or resell any usage. One key is enough. Until one is saved, no agent can work for you.

## Get a key
- **Anthropic**: create an API key in the Claude Console (platform.claude.com), under API keys. If you have a Claude Max, Ultra or Team plan, it includes monthly API credits. Link a Console organisation to your plan first; the key you create there uses those credits.
- **OpenAI**: create an API key on the OpenAI platform (platform.openai.com), under API keys. The account needs API credit; a ChatGPT subscription does not include it.
- Use an ordinary API key. Signing in with a Claude or ChatGPT subscription is not possible, and neither a sign-in token nor an admin key is accepted.

## Save it
Open the menu under your initial (top right) and choose **Settings**. Under **API keys**, press **Add Anthropic key** or **Add OpenAI key**, paste the key and press **Save key**. The key is checked with the company before it is saved.

The key is stored encrypted and is never shown again. Settings shows only its last four characters and whether it is **Working**.

- **Replace** saves a different key.
- **Remove** deletes it. Work it is paying for pauses, or continues with your other key if you have one.

## With a key from both
**Default models from**, under the keys, says whose models your agents use when they follow a default model, and so which company bills you. It starts with the first key you saved. An agent set to one exact model always uses the key of that model's company.

If the chosen key stops working, your work pauses. It never moves to the other company by itself; change **Default models from** if you want that.

## Whose key pays
Each ticket is paid with exactly one key, and the ticket's page says whose: **Paid with your API key**, or **Paid with the API key of** the person named.
- What you start (a ticket, a brief, a briefing or work schedule, a chat message) is paid with your key when you have one that works.
- In a project someone added you to, what you start is paid with the owner's key while you have no working key of your own. See [People in a project](/tutorials/people).
- If neither you nor the project's owner has a working key, you are told so and nothing starts.
- Tickets opened from a brief are paid with the key that pays for the brief. A schedule's runs are paid with the key of whoever created the schedule or changed it last.
- A chat answer is paid by whoever asked, also when the message is about a ticket someone else pays for.
- Reviewing, approving or retrying a ticket does not change who pays for it.
- When a person leaves a project, what they were paying for there is paid by the owner from then on.

## How much runs at once
Your key pays for at most a few agent runs at the same time. When more work is ready, it waits its turn and starts by itself; nothing fails. This keeps one person's work from taking every worker on the platform.

## When a key stops working
- **Refused**: the key was deleted or disabled. Press **Replace** and save one that works.
- **Out of credit**: the account behind the key has no credit left. The credits that come with a Claude plan are renewed each month. Add credit at the company, then press **Check again**. To find out whether there is credit, one very short message is sent with your key; it costs a small fraction of a cent.

In both cases the key's owner gets a notification, tickets paid with the key show **Work is paused** with the reason, and schedules paid with it pause. Nothing is lost and no attempt is counted as failed. Work continues once the key works again; a paused schedule needs **Resume**.
