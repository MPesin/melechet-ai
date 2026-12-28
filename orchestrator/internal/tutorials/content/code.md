A project's files are an ordinary Git repository. The **Code** section of the project's page is where you take them out, and where you bring in code you already have.

## Take the files out
Press **Download as zip** for the files as they are now, everything the team has finished included. The zip holds no history.

With Git you get the history too, and later changes with one command. Under **Get the code with Git**, copy the command and run it in a terminal on your computer. Git asks for a password: paste your access token (below). After that, `git pull` in that folder gets what the team finished since.

To put the project on GitHub or another site, add that site as a second remote in your copy and push to it, as with any repository.

## Make an access token
Press **Make an access token** and copy it at once: it is shown only once. Use it where Git asks for a password.

- The token is yours alone and opens only this project. It cannot sign in to Melechet AI.
- **Make a new token** replaces it; the old one stops working. **Remove token** ends Git access.
- It stops working when you leave the project or your account is suspended.

To have Git remember it, use Git's own credential helper, for example `git config --global credential.helper store`.

## Bring in your own code
A public repository is easiest: paste its address under **Git URL (optional)** when you create the project.

For a folder on your computer or a private repository, push it. Only the project's owner can.
1. Create a project and leave **Git URL (optional)** empty. Do not create a ticket yet.
2. In a terminal, go to your folder. If it is not a Git repository yet, run `git init`, `git add -A` and `git commit -m "First version"`. Check first that no passwords or keys are among the files: the agents will be able to read everything you push.
3. Run the two commands shown under **Bring in your own code**, and paste your access token when Git asks for a password.

The first push replaces the empty project's own first commit, which is why its command has `--force` in it. Once the project has a ticket, its history can only be added to.

## Work on the code yourself
You can go on working on your copy while the team works on theirs. `git pull melechet main` gets what they finished, and `git push melechet HEAD:main` sends your commits. A push goes straight into the project: no agent reviews it, and work under way is merged on top of it. If the project has work you do not have, the push is refused until you pull.

## Trust the certificate
When Melechet AI runs on your own computer, its address (`https://localhost:` and a port) has a certificate made by that computer, which Git does not know. The first time, Git stops with a message about a certificate. In the folder where you installed Melechet AI, run `scripts/trust-certificate.sh` once. It makes Git trust this one address and nothing else.

## Who can do what
Everyone in the project can take the code out. Only its owner can push. See [People in a project](/tutorials/people).
