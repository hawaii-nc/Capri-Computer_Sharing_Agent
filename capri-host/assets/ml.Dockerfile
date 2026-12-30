FROM python:3.12-slim
ARG TORCH_INDEX=https://pypi.org/simple
RUN pip install --no-cache-dir numpy && pip install --no-cache-dir torch --index-url ${TORCH_INDEX}
