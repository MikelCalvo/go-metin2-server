"""Exercise the aggregate shell gate directly, without third-party YAML dependencies."""
import os
from pathlib import Path
import subprocess
import unittest

class AggregateGateTests(unittest.TestCase):
    def test_success_failure_and_skips(self):
        text = (Path(__file__).resolve().parents[1] / '.github/workflows/ci.yml').read_text()
        gate = text.split('  verify:', 1)[1].split('        run: |', 1)[1]
        script = '\n'.join(line[10:] if line.startswith('          ') else line for line in gate.splitlines())
        cases = [(True,'success','skipped','skipped','success',True),
                 (False,'success','success','success','success',True),
                 (False,'success','failure','skipped','success',False),
                 (True,'failure','skipped','skipped','skipped',False),
                 (True,'success','skipped','skipped','failure',False)]
        for docs,changes,go,docker,links,passed in cases:
            env=dict(os.environ,DOCS_ONLY=str(docs).lower(),CHANGES=changes,GO=go,DOCKER=docker,DOCS=links)
            result=subprocess.run(['/bin/sh','-c',script],env=env,capture_output=True,text=True,timeout=10)
            self.assertEqual(result.returncode == 0,passed,result.stdout+result.stderr)


class WorkflowRunStampTests(unittest.TestCase):
    root = Path(__file__).resolve().parents[1]

    def test_ci_and_docker_forward_and_assert_both_targets(self):
        workflow = (self.root / '.github/workflows/ci.yml').read_text()
        host = workflow.split('      - name: Build binaries', 1)[1].split('\n  docker-build:', 1)[0]
        self.assertIn('.WorkflowRunID=${GITHUB_RUN_ID:-}', host)
        self.assertIn('"workflow_run_id"', host)
        self.assertIn('${GITHUB_RUN_ID:-}', host)
        build = (self.root / 'Dockerfile').read_text().split('FROM gcr.io/', 1)[0]
        self.assertIn('ARG GITHUB_RUN_ID=', build)
        self.assertEqual(build.count('.WorkflowRunID=${GITHUB_RUN_ID}'), 3)
        for name, end in [('Build runtime image', 'Build debug runtime image'),
                          ('Build debug runtime image', '\n  docs-links:')]:
            section = workflow.split('      - name: ' + name, 1)[1].split(end, 1)[0]
            self.assertIn('--build-arg GITHUB_RUN_ID=', section)
            self.assertIn('["commit"]', section)
            self.assertIn('["workflow_run_id"]', section)
            self.assertIn('!= "${GITHUB_RUN_ID', section)

if __name__ == '__main__': unittest.main()
