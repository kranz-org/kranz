"""Small, local workloads for the resource monitor example."""

import subprocess
import sys
import time


def cpu_tree():
    workers = [
        subprocess.Popen([sys.executable, __file__, "cpu-worker"])
        for _ in range(2)
    ]
    try:
        for worker in workers:
            worker.wait()
    finally:
        for worker in workers:
            if worker.poll() is None:
                worker.terminate()
                worker.wait()


def cpu_worker():
    while True:
        for _ in range(12):
            deadline = time.monotonic() + 0.2
            while time.monotonic() < deadline:
                pass
            time.sleep(0.3)
        time.sleep(4)


def memory_worker():
    while True:
        buffer = bytearray(64 * 1024 * 1024)
        for offset in range(0, len(buffer), 4096):
            buffer[offset] = 1
        time.sleep(6)
        del buffer
        time.sleep(4)


if __name__ == "__main__":
    workloads = {"cpu-tree": cpu_tree, "cpu-worker": cpu_worker, "memory": memory_worker}
    workloads[sys.argv[1]]()
