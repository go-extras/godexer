package engine_test

import (
	"testing"
	"testing/synctest"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/internal/conformance"
)

// resumeCases are resumed runs that the conformance suite does not cover. They
// use its harness.
const resumeCases = `
- name: value that is not kept strikes where it is read in full
  source: |
    exec ["gen"] as pw:
        sensitive: ["stdout"]

    values:
        token: pw.stdout

    exec ["next"]

    exec ["use"]:
        stdin: token
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["gen"]}, result: {exitCode: 0, stdout: "abc", stderr: ""}}
      - {machine: local, operation: exec, args: {cmd: ["next"]}, result: {exitCode: 1, stdout: "", stderr: ""}}
  world:
    - {machine: local, operation: exec, args: {cmd: ["next"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: failed
  error: {code: GDX4013, at: "10:12"}
  calls:
    - {machine: local, operation: exec, args: {cmd: ["next"]}}
- name: value that is not kept is never tolerated
  source: |
    exec ["gen"] as pw:
        sensitive: ["stdout"]

    exec ["next"]

    exec ["use"]:
        stdin: pw.stdout
        policy:
            allowFail: true
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["gen"]}, result: {exitCode: 0, stdout: "abc", stderr: ""}}
      - {machine: local, operation: exec, args: {cmd: ["next"]}, result: {exitCode: 1, stdout: "", stderr: ""}}
  world:
    - {machine: local, operation: exec, args: {cmd: ["next"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: failed
  error: {code: GDX4013, at: "7:15"}
  calls:
    - {machine: local, operation: exec, args: {cmd: ["next"]}}
- name: argument of a module waits until it is read
  files:
    main.gdx: |
      import "./use.gdx" as use

      exec ["gen"] as g

      use:
          text: g.stdout
    use.gdx: |
      param text: string = ""

      exec ["first"]

      exec ["second"]
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["gen"]}, result: {exitCode: 0, stdout: "abc", stderr: ""}, duration: {"$duration": "9s"}}
    cancelAt: {"$duration": "3s"}
  unknown: done
  world:
    - {machine: local, operation: exec, args: {cmd: ["first"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
    - {machine: local, operation: exec, args: {cmd: ["second"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: success
  calls:
    - {module: use.gdx}
    - {machine: local, operation: exec, args: {cmd: ["first"]}, file: use.gdx}
    - {machine: local, operation: exec, args: {cmd: ["second"]}, file: use.gdx}
- name: group that would start again with an unknown outcome inside
  source: |
    group "Site":
        steps:
            exec ["one"]

            exec ["two"]

        always:
            message "cleanup"
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["one"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
      - {machine: local, operation: exec, args: {cmd: ["two"]}, result: {exitCode: 0, stdout: "", stderr: ""}, duration: {"$duration": "9s"}}
    cancelAt: {"$duration": "3s"}
  world: []
  status: failed
  error: {code: GDX5401, at: "1:1"}
  calls: []
- name: group starts again when the person says repeat
  source: |
    group "Site":
        steps:
            exec ["one"]

            exec ["two"]

        always:
            message "cleanup"
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["one"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
      - {machine: local, operation: exec, args: {cmd: ["two"]}, result: {exitCode: 0, stdout: "", stderr: ""}, duration: {"$duration": "9s"}}
    cancelAt: {"$duration": "3s"}
  unknown: repeat
  world:
    - {machine: local, operation: exec, args: {cmd: ["one"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
    - {machine: local, operation: exec, args: {cmd: ["two"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: success
  calls:
    - {machine: local, operation: exec, args: {cmd: ["one"]}}
    - {machine: local, operation: exec, args: {cmd: ["two"]}}
    - {operation: message, args: {text: "cleanup"}}
- name: step that counts as done takes the hook steps that ended
  source: |
    exec ["migrate"] as m:
        on failure:
            message "undo"
        always:
            message "report"

    exec ["finish"]

    output: m.changed
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["migrate"]}, result: {exitCode: 0, stdout: "", stderr: ""}, duration: {"$duration": "9s"}}
    cancelAt: {"$duration": "3s"}
  unknown: done
  world:
    - {machine: local, operation: exec, args: {cmd: ["finish"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: success
  output: null
  calls:
    - {machine: local, operation: exec, args: {cmd: ["finish"]}}
- name: guard is not evaluated again for a step that ran
  source: |
    exec ["probe"] as p:
        sensitive: ["stdout"]

    exec ["fix"]:
        when: p.stdout == "broken"
  earlier:
    world:
      - {machine: local, operation: exec, args: {cmd: ["probe"]}, result: {exitCode: 0, stdout: "broken", stderr: ""}}
      - {machine: local, operation: exec, args: {cmd: ["fix"]}, result: {exitCode: 1, stdout: "", stderr: ""}}
  world:
    - {machine: local, operation: exec, args: {cmd: ["fix"]}, result: {exitCode: 0, stdout: "", stderr: ""}}
  status: success
  calls:
    - {machine: local, operation: exec, args: {cmd: ["fix"]}}
`

func TestResume(t *testing.T) {
	var cases []conformance.RunCase
	if err := yaml.Unmarshal([]byte(resumeCases), &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { runCase(t, &c) })
		})
	}
}
