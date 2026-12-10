# Make the bot for gadfly's review sweep

Orca makes a bot only from its own app, so the first step is yours.

1. In Orca, make a new bot, and name it exactly:

   {{botName}}

   To use a bot that you already have, skip this step and the next two, and give orca-bots the bot's name: `{{orcaBots}} settings set gadfly-review.name "<its name>"`.

2. Give it this description:

   {{describe}}

3. Give it gadfly's image, if you like. `{{orcaBots}} gadfly-review image {{image}}` writes the image to that file, for you to choose as the bot's image in Orca.

4. Run `{{orcaBots}} gadfly-review setup`. It finds the bot by its name and leaves the bot's own files alone. It adds the Orca project `{{project}}` when there is none, and two automations of the bot, both turned off:
   - `{{sweepName}}`, on the schedule `{{sweepSchedule}}`. Its precheck is `{{sweepCheck}}`, which asks `gadfly sweep --check`, so an hour with nothing to do starts no agent.
   - `{{dailyName}}`, on the schedule `{{dailySchedule}}`. Its precheck is `{{dailyCheck}}`.
5. Read each automation in Orca, and turn it on.

`{{orcaBots}} gadfly-review status` shows the bot and both automations at any time.
