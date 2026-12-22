package reqs

import "strings"

// known are the packages of imports whose package is not installed: those
// named otherwise, then common ones named alike. A name that is in neither
// is reported, not guessed: a wrong guess installs a stranger's package.
var known = func() map[string]string {
	m := map[string]string{
		"attr": "attrs", "bs4": "beautifulsoup4", "Crypto": "pycryptodome", "cv2": "opencv-python", "dateutil": "python-dateutil",
		"discord": "discord.py", "docx": "python-docx", "dotenv": "python-dotenv", "fitz": "PyMuPDF", "flask_cors": "Flask-Cors",
		"flask_login": "Flask-Login", "flask_migrate": "Flask-Migrate", "flask_sqlalchemy": "Flask-SQLAlchemy", "git": "GitPython",
		"github": "PyGithub", "jose": "python-jose", "jwt": "PyJWT", "magic": "python-magic", "MySQLdb": "mysqlclient",
		"OpenSSL": "pyOpenSSL", "PIL": "pillow", "pptx": "python-pptx", "psycopg2": "psycopg2-binary", "pythoncom": "pywin32",
		"rest_framework": "djangorestframework", "serial": "pyserial", "skimage": "scikit-image", "sklearn": "scikit-learn",
		"slugify": "python-slugify", "socketio": "python-socketio", "telegram": "python-telegram-bot", "usb": "pyusb",
		"win32api": "pywin32", "win32con": "pywin32", "win32gui": "pywin32", "yaml": "PyYAML", "zmq": "pyzmq",
	}
	for _, n := range strings.Fields(`aiofiles aiohttp alembic anthropic anyio asyncpg attrs boto3 botocore celery certifi cffi
		chardet click colorama cryptography dash django docker duckdb fastapi flask gevent grpc gunicorn h5py httpx hypothesis
		jinja2 joblib jsonschema keras langchain librosa lxml markdown marshmallow matplotlib mypy networkx nltk numba numpy
		openai openpyxl orjson pandas paramiko passlib peewee pendulum playwright plotly polars psutil psycopg pyarrow pydantic
		pydantic_settings pygame pygments pymongo pymysql pytest pytz redis regex requests rich scipy scrapy seaborn selenium
		sentry_sdk shapely simplejson six spacy sqlalchemy sqlmodel starlette statsmodels streamlit structlog sympy tabulate
		tenacity tensorflow textual tiktoken tokenizers toml tomlkit torch torchaudio torchvision tornado tqdm transformers
		trio typer typing_extensions ujson urllib3 uvicorn uvloop watchdog websocket websockets werkzeug xgboost`) {
		if _, ok := m[n]; !ok {
			m[n] = strings.ReplaceAll(n, "_", "-")
		}
	}
	m["grpc"], m["websocket"] = "grpcio", "websocket-client"
	return m
}()

// PackageOf is the package an import comes from, "" when it is not known.
func PackageOf(module string) string {
	root, _, _ := strings.Cut(module, ".")
	return known[root]
}
