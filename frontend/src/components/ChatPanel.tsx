import { useState, useRef, useEffect, useMemo, memo, useCallback } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { useStore } from '../store';
import { useI18n } from '../i18n';
import CodeBlock from './CodeBlock';
import { cleanReply, foldTurns, FoldedTurn, SessionFile, parseSessionLog } from '../utils/chatUtils';

// Memoized markdown code component to avoid re-creating on each render
const mdComponents = { code: ({ className, children }: any) => <CodeBlock className={className}>{children}</CodeBlock> };
const remarkPlugins = [remarkGfm];

// Memoized single message to avoid re-rendering all messages when one streams
const MessageItem = memo(function MessageItem({ msg, idx, expandedTurns, toggleTurn, sendFailed }: {
  msg: any; idx: number; expandedTurns: Set<string>; toggleTurn: (key: string) => void; sendFailed: string;
}) {
  if (msg.role === 'agent') {
    const turns = foldTurns(msg.content);
    if (turns && turns.length > 1) {
      return (
        <div className="msg agent">
          <div className="msg-bubble msg-folded-container">
            {turns.map((turn, ti) => {
              const turnKey = `${idx}-${ti}`;
              const isExpanded = turn.isLast || expandedTurns.has(turnKey);
              return (
                <div key={ti} className={`turn-block ${isExpanded ? 'expanded' : 'collapsed'}`}>
                  {!turn.isLast && (
                    <div className="turn-header" onClick={() => toggleTurn(turnKey)}>
                      <span className="turn-chevron">{isExpanded ? '▾' : '▸'}</span>
                      <span className="turn-label">Turn {turn.turnNumber}</span>
                      {!isExpanded && <span className="turn-summary">{turn.summary}</span>}
                    </div>
                  )}
                  {isExpanded && (
                    <div className="turn-content">
                      <ReactMarkdown remarkPlugins={remarkPlugins} components={mdComponents}>{turn.content}</ReactMarkdown>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
          {msg.status === 'error' && <span className="msg-error">{sendFailed}</span>}
        </div>
      );
    }
    return (
      <div className="msg agent">
        <div className="msg-bubble">
          {msg.status === 'streaming'
            ? <pre style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word', margin: 0, fontFamily: 'inherit', fontSize: 'inherit' }}>{cleanReply(msg.content)}</pre>
            : <ReactMarkdown remarkPlugins={remarkPlugins} components={mdComponents}>{cleanReply(msg.content)}</ReactMarkdown>
          }
        </div>
        {msg.status === 'error' && <span className="msg-error">{sendFailed}</span>}
      </div>
    );
  }
  // User message
  return (
    <div className="msg user">
      <div className="msg-bubble">
        {msg.images && msg.images.length > 0 && (
          <div className="msg-images">
            {msg.images.map((img: string, i: number) => (
              <img key={i} src={img} alt="" className="msg-image" />
            ))}
          </div>
        )}
        {msg.content}
      </div>
      {msg.status === 'error' && <span className="msg-error">{sendFailed}</span>}
    </div>
  );
});

function ChatPanel() {
  // Use individual selectors to avoid re-rendering on unrelated store changes
  const messages = useStore(s => s.messages);
  const sendMessage = useStore(s => s.sendMessage);
  const getActiveInstance = useStore(s => s.activeInstance);
  const clearChat = useStore(s => s.clearChat);
  const interruptChat = useStore(s => s.interruptChat);
  const toggleInstance = useStore(s => s.toggleInstance);
  const toggleFeature = useStore(s => s.toggleFeature);
  const storeSetLLM = useStore(s => s.switchLLM);
  const setIMChannel = useStore(s => s.setIMChannel);
  const llmConfigs = useStore(s => s.llmConfigs);
  const fetchLLMs = useStore(s => s.fetchLLMs);
  const attachedPort = useStore(s => s.attachedPort);
  const detachInstance = useStore(s => s.detachInstance);
  const replayMode = useStore(s => s.replayMode);
  const setReplayMode = useStore(s => s.setReplayMode);
  const replaySessions = useStore(s => s.replaySessions);
  const replaySteps = useStore(s => s.replaySteps);
  const replayIndex = useStore(s => s.replayIndex);
  const fetchReplaySessions = useStore(s => s.fetchReplaySessions);
  const loadReplaySession = useStore(s => s.loadReplaySession);
  const setReplayIndex = useStore(s => s.setReplayIndex);

  const { t, tf } = useI18n();
  const activeInstance = getActiveInstance();
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const inputValueRef = useRef('');
  const setInput = (val: string) => { inputValueRef.current = val; if (inputRef.current) inputRef.current.value = val; };
  const getInput = () => inputValueRef.current;
  const [pastedImages, setPastedImages] = useState<string[]>([]);
  const [attachedFiles, setAttachedFiles] = useState<{ name: string; type: string; content: string }[]>([]);
  const [isDragging, setIsDragging] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [toast, setToast] = useState('');
  const [showLLMSelect, setShowLLMSelect] = useState(false);
  const [showIMSelect, setShowIMSelect] = useState(false);
  const [expandedTurns, setExpandedTurns] = useState<Set<string>>(new Set());
  const [showSessionRestore, setShowSessionRestore] = useState(false);
  const [sessions, setSessions] = useState<SessionFile[]>([]);
  const [sessionsLoading, setSessionsLoading] = useState(false);
  const messagesEndRef = useRef<HTMLDivElement>(null);

  // --- Input History (↑/↓) ---
  const [inputHistory, setInputHistory] = useState<string[]>(() => {
    try { return JSON.parse(localStorage.getItem('ga_input_history') || '[]'); } catch { return []; }
  });
  const [historyIndex, setHistoryIndex] = useState(-1); // -1 = current draft
  const [draftInput, setDraftInput] = useState(''); // saves current input when browsing history

  // --- Long conversation: only render last N messages ---
  const MAX_VISIBLE = 30;
  const [showAll, setShowAll] = useState(false);

  const showToast = (msg: string) => { setToast(msg); setTimeout(() => setToast(''), 2000); };

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  const handleSend = () => {
    const input = getInput();
    if (!input.trim() && pastedImages.length === 0 && attachedFiles.length === 0) return;
    if (input.trim()) {
      const newHistory = [input.trim(), ...inputHistory.filter(h => h !== input.trim())].slice(0, 50);
      setInputHistory(newHistory);
      localStorage.setItem('ga_input_history', JSON.stringify(newHistory));
    }
    sendMessage(input, pastedImages, attachedFiles.length > 0 ? attachedFiles : undefined);
    setInput('');
    setPastedImages([]);
    setAttachedFiles([]);
    setHistoryIndex(-1);
    setDraftInput('');
  };

  const handlePaste = (e: React.ClipboardEvent) => {
    const items = e.clipboardData.items;
    for (let i = 0; i < items.length; i++) {
      if (items[i].type.startsWith('image/')) {
        const file = items[i].getAsFile();
        if (file) {
          const reader = new FileReader();
          reader.onload = (ev) => {
            setPastedImages(prev => [...prev, ev.target?.result as string]);
            showToast(tf('pasteImage', { n: pastedImages.length + 1 }));
          };
          reader.readAsDataURL(file);
        }
      }
    }
  };

  const MAX_FILE_SIZE = 50 * 1024;

  const processFiles = (fileList: FileList) => {
    Array.from(fileList).forEach(file => {
      if (file.type.startsWith('image/')) {
        const reader = new FileReader();
        reader.onload = (ev) => setPastedImages(prev => [...prev, ev.target?.result as string]);
        reader.readAsDataURL(file);
      } else if (file.type.startsWith('text/') || /\.(py|js|ts|tsx|go|rs|c|cpp|h|java|json|yaml|yml|toml|md|txt|csv|sh|bat|sql|html|css|xml|ini|cfg|conf|log)$/i.test(file.name)) {
        if (file.size > MAX_FILE_SIZE) {
          const reader = new FileReader();
          reader.onload = (ev) => {
            const text = (ev.target?.result as string).slice(0, MAX_FILE_SIZE);
            setAttachedFiles(prev => [...prev, { name: file.name + ' (truncated)', type: file.type || 'text/plain', content: text }]);
          };
          reader.readAsText(file);
        } else {
          const reader = new FileReader();
          reader.onload = (ev) => {
            setAttachedFiles(prev => [...prev, { name: file.name, type: file.type || 'text/plain', content: ev.target?.result as string }]);
          };
          reader.readAsText(file);
        }
      } else {
        showToast(`Unsupported: ${file.name}`);
      }
    });
  };

  const handleDragOver = (e: React.DragEvent) => { e.preventDefault(); setIsDragging(true); };
  const handleDragLeave = (e: React.DragEvent) => { e.preventDefault(); setIsDragging(false); };
  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setIsDragging(false);
    if (e.dataTransfer.files.length > 0) processFiles(e.dataTransfer.files);
  };
  const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
    if (e.target.files && e.target.files.length > 0) processFiles(e.target.files);
    e.target.value = '';
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      handleSend();
    }
    const curInput = getInput();
    // ↑ browse older history
    if (e.key === 'ArrowUp' && !e.shiftKey) {
      const textarea = e.target as HTMLTextAreaElement;
      if (textarea.selectionStart === 0 || curInput === '') {
        if (inputHistory.length > 0 && historyIndex < inputHistory.length - 1) {
          e.preventDefault();
          const newIdx = historyIndex + 1;
          if (historyIndex === -1) setDraftInput(curInput);
          setHistoryIndex(newIdx);
          setInput(inputHistory[newIdx]);
        }
      }
    }
    // ↓ browse newer history
    if (e.key === 'ArrowDown' && !e.shiftKey) {
      const textarea = e.target as HTMLTextAreaElement;
      if (textarea.selectionStart === curInput.length || curInput === '') {
        if (historyIndex > 0) {
          e.preventDefault();
          const newIdx = historyIndex - 1;
          setHistoryIndex(newIdx);
          setInput(inputHistory[newIdx]);
        } else if (historyIndex === 0) {
          e.preventDefault();
          setHistoryIndex(-1);
          setInput(draftInput);
        }
      }
    }
  };

  // Session restore
  const fetchSessions = async () => {
    if (!activeInstance) return;
    setSessionsLoading(true);
    try {
      const res = await fetch(`/api/instances/${activeInstance.id}/sessions`);
      if (res.ok) {
        const data = await res.json();
        setSessions(data || []);
      }
    } catch { /* ignore */ }
    setSessionsLoading(false);
  };

  const restoreSession = async (filename: string) => {
    if (!activeInstance) return;
    try {
      const res = await fetch(`/api/instances/${activeInstance.id}/sessions/${encodeURIComponent(filename)}`);
      if (res.ok) {
        const text = await res.text();
        const msgs = parseSessionLog(text);
        if (msgs.length > 0) {
          useStore.setState({
            messages: msgs.map(m => ({ role: m.role, content: m.content, status: 'done' as const }))
          });
          showToast(`Restored ${msgs.length} messages`);
        } else {
          showToast('No messages parsed');
        }
      }
    } catch { showToast('Restore failed'); }
    setShowSessionRestore(false);
  };

  // Toggle turn expansion
  const toggleTurn = useCallback((key: string) => {
    setExpandedTurns(prev => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  const currentLLM = activeInstance ? llmConfigs.find(c => c.index === activeInstance.llm_no) : null;

  const imChannels = [
    { id: '', name: t.imNone },
    { id: 'qq', name: t.imQQ, hint: t.imHintQQ },
    { id: 'telegram', name: t.imTelegram, hint: t.imHintTelegram },
    { id: 'discord', name: t.imDiscord, hint: t.imHintDiscord },
    { id: 'wechat', name: t.imWechat, hint: t.imHintWechat },
    { id: 'wecom', name: t.imWecom, hint: t.imHintWecom },
    { id: 'dingtalk', name: t.imDingtalk, hint: t.imHintDingtalk },
    { id: 'feishu', name: t.imFeishu, hint: t.imHintFeishu },
  ];

  // Welcome screen when no instance selected
  if (!activeInstance && attachedPort) {
    return (
      <div className="chat-panel">
        <div className="attached-ga-header">
          <span>External 已连接外部 GA (端口 {attachedPort})</span>
          <button className="detach-btn" onClick={detachInstance}>断开</button>
        </div>
        <iframe
          className="attached-ga-iframe"
          src={`http://localhost:${attachedPort}`}
          title={`GA :${attachedPort}`}
        />
      </div>
    );
  }

  if (!activeInstance) {
    return (
      <div className="chat-panel">
        <div className="welcome-screen">
          <img className="welcome-icon" src="/chilishark.png" alt="chilishark" />
          <h2>{t.welcomeTitle}</h2>
          <p>{t.welcomeDesc}</p>
          <div className="welcome-steps">
            <div className="welcome-step" dangerouslySetInnerHTML={{ __html: `<span class="step-num">1</span>${t.step1}` }} />
            <div className="welcome-step"><span className="step-num">2</span>{t.step2}</div>
            <div className="welcome-step"><span className="step-num">3</span>{t.step3}</div>
          </div>
          <button className="welcome-create-btn" onClick={() => {
            fetchLLMs();
            document.querySelector('.add-btn')?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
          }}>{t.createNow}</button>
        </div>
      </div>
    );
  }

  return (
    <div className="chat-panel">
      {/* Header */}
      <div className="chat-header">
        <div className="ch-left">
          <span className={`ch-dot ${activeInstance.status === 'running' || activeInstance.status === 'busy' ? 'green' : 'gray'}`} />
          <span className="ch-name">{activeInstance.name}</span>
          <span className="ch-status">{activeInstance.status === 'running' || activeInstance.status === 'busy' ? t.statusRunning : t.statusStopped}</span>
        </div>
        <div className="ch-actions">
          {activeInstance.status !== 'running' && activeInstance.status !== 'busy' && (
            <button className="ch-btn" onClick={() => toggleInstance(activeInstance.id)}>{t.resume}</button>
          )}
          <button className="ch-btn" onClick={clearChat}>{t.newChat}</button>
          {(activeInstance.status === 'running' || activeInstance.status === 'busy') && (
            <button className="ch-btn danger" onClick={() => interruptChat(activeInstance!.id)}>{t.interrupt}</button>
          )}
          <button className="ch-btn" onClick={() => { fetchLLMs(); setShowLLMSelect(true); }}>
            LLM {currentLLM ? currentLLM.name : 'LLM'}
          </button>
          <button className="ch-btn" onClick={() => setShowIMSelect(true)}>
            IM {activeInstance.im_channel || t.noIM}
          </button>
          <button className="ch-btn" onClick={() => { fetchSessions(); setShowSessionRestore(true); }}>
            Sessions
          </button>
          <button className={`ch-btn ${replayMode ? 'active' : ''}`} onClick={() => {
            if (!replayMode && activeInstance) { fetchReplaySessions(activeInstance.id); }
            setReplayMode(!replayMode);
          }}>
            Replay
          </button>
        </div>
      </div>

      {/* Replay Mode */}
      {replayMode && (
        <div className="replay-panel">
          <div className="replay-header">
            <select className="replay-session-select" onChange={e => { if (e.target.value && activeInstance) loadReplaySession(activeInstance.id, e.target.value); }}>
              <option value="">Select session...</option>
              {replaySessions.map((s: any) => (
                <option key={s.filename} value={s.filename}>{s.filename.replace('model_responses_', '').replace('.txt', '')} ({(s.size / 1024).toFixed(0)}K)</option>
              ))}
            </select>
            <div className="replay-controls">
              <button onClick={() => setReplayIndex(Math.max(0, replayIndex - 1))} disabled={replayIndex <= 0}>‹</button>
              <span>{replayIndex + 1} / {replaySteps.length || 1}</span>
              <button onClick={() => setReplayIndex(Math.min(replaySteps.length - 1, replayIndex + 1))} disabled={replayIndex >= replaySteps.length - 1}>›</button>
            </div>
          </div>
          <div className="replay-timeline">
            {replaySteps.map((step: any, i: number) => (
              <div key={i} className={`replay-step ${step.type} ${i === replayIndex ? 'active' : ''} ${i <= replayIndex ? 'visible' : ''}`} onClick={() => setReplayIndex(i)}>
                <div className="replay-step-marker">
                  <span className={`replay-dot ${step.type}`} />
                  <span className="replay-step-type">{step.type}{step.tool_name ? `: ${step.tool_name}` : ''}</span>
                  {step.timestamp && <span className="replay-step-time">{step.timestamp.split(' ')[1] || step.timestamp}</span>}
                </div>
                {i === replayIndex && (
                  <pre className="replay-step-content">{step.content}</pre>
                )}
              </div>
            ))}
            {replaySteps.length === 0 && <p style={{ color: 'var(--text-3)', padding: '20px', textAlign: 'center' }}>Select a session to replay</p>}
          </div>
        </div>
      )}

      {/* Messages */}
      {!replayMode && <div className="messages-area">
        {(() => {
          const totalCount = messages.length;
          const visibleMessages = (!showAll && totalCount > MAX_VISIBLE)
            ? messages.slice(totalCount - MAX_VISIBLE)
            : messages;
          const startIdx = (!showAll && totalCount > MAX_VISIBLE) ? totalCount - MAX_VISIBLE : 0;
          return (
            <>
              {!showAll && totalCount > MAX_VISIBLE && (
                <div className="load-more-bar">
                  <button className="load-more-btn" onClick={() => setShowAll(true)}>
                    ↑ Show all {totalCount} 条消息（当前显示最近 {MAX_VISIBLE} 条）
                  </button>
                </div>
              )}
              {visibleMessages.map((msg, idx) => (
                <MessageItem
                  key={startIdx + idx}
                  msg={msg}
                  idx={startIdx + idx}
                  expandedTurns={expandedTurns}
                  toggleTurn={toggleTurn}
                  sendFailed={t.sendFailed}
                />
              ))}
            </>
          );
        })()}
        <div ref={messagesEndRef} />
      </div>}

      {/* Autonomous Action Panel */}
      {activeInstance && activeInstance.status !== 'stopped' && (
        <div className="autonomous-panel">
          <div
            className="autonomous-idle-btn"
            onClick={() => {
              if (!activeInstance.autonomous) {
                toggleFeature(activeInstance.id, 'autonomous');
              }
              sendMessage('[AUTO] 用户已经离开超过30分钟，作为自主智能体，请阅读自动化sop，执行自动任务。');
            }}
          >
            开始空闲自主行动
          </div>
          <div
            className={`autonomous-toggle-btn ${activeInstance.autonomous ? 'active' : ''}`}
            onClick={() => toggleFeature(activeInstance.id, 'autonomous')}
          >
            <span className="autonomous-icon">{activeInstance.autonomous ? '⏸' : '▶'}</span>
            <span>{activeInstance.autonomous ? '停止自主行动' : '允许自主行动'}</span>
          </div>
          <div className="autonomous-status">
            <span className={`autonomous-status-dot ${activeInstance.autonomous ? 'active' : 'stopped'}`} />
            <span className="autonomous-status-text">
              {activeInstance.autonomous ? '自主行动已启用' : '自主行动已停止'}
            </span>
          </div>
        </div>
      )}

      {/* Input Area */}
      <div className={`input-area ${isDragging ? 'chat-drop-active' : ''}`} onDragOver={handleDragOver} onDragLeave={handleDragLeave} onDrop={handleDrop}>
        {/* Status Indicator */}
        <div className="ga-status-bar">
          <span className={`ga-status-dot ${activeInstance.status === 'busy' ? 'busy' : activeInstance.status === 'running' ? 'idle' : 'off'}`} />
          <span className="ga-status-text">
            {activeInstance.status === 'busy' ? '● GA 正在处理中...' : activeInstance.status === 'running' ? '● GA 空闲，等待输入' : '● GA 未运行'}
          </span>
          <span style={{marginLeft:'auto', color:'var(--accent2)', fontSize:'12px'}}>{currentLLM ? `${currentLLM.name} (#${currentLLM.index})` : t.llmNotConfigured}</span>
        </div>
        {/* Image Preview */}
        {pastedImages.length > 0 && (
          <div className="image-preview-row">
            {pastedImages.map((img, idx) => (
              <div key={idx} className="img-preview-item">
                <img src={img} alt="" />
                <span className="img-remove" onClick={() => setPastedImages(prev => prev.filter((_, i) => i !== idx))}>✕</span>
              </div>
            ))}
          </div>
        )}
        {/* File Attachments Preview */}
        {attachedFiles.length > 0 && (
          <div className="attached-files-row">
            {attachedFiles.map((f, idx) => (
              <div key={idx} className="attached-file-item">
                <span className="attached-file-name">{f.name}</span>
                <span className="attached-file-size">{(f.content.length / 1024).toFixed(1)}KB</span>
                <span className="attached-file-remove" onClick={() => setAttachedFiles(prev => prev.filter((_, i) => i !== idx))}>✕</span>
              </div>
            ))}
          </div>
        )}
        <div className="input-row">
          <input type="file" ref={fileInputRef} style={{display:'none'}} multiple onChange={handleFileSelect} />
          <button className="attach-btn" onClick={() => fileInputRef.current?.click()} title="Attach file">&#128206;</button>
          <textarea
            ref={inputRef}
            className="chat-input"
            placeholder={isDragging ? 'Drop files here...' : t.inputPlaceholder}
            defaultValue=""
            onInput={e => { inputValueRef.current = (e.target as HTMLTextAreaElement).value; }}
            onPaste={handlePaste}
            onKeyDown={handleKeyDown}
            rows={2}
          />
          <button className="send-btn" onClick={handleSend} disabled={false}>{t.send}</button>
          {activeInstance.status === 'busy' && (
            <button className="interrupt-btn" onClick={() => interruptChat(activeInstance.id)}>Stop {t.interrupt || '打断'}</button>
          )}
        </div>
        <div className="input-hints">
          <span>{attachedFiles.length > 0 ? `${attachedFiles.length} file(s) attached` : pastedImages.length > 0 ? tf('pastedCount', { n: pastedImages.length }) : t.supportPaste}</span>
        </div>
      </div>

      {/* LLM Select Modal */}
      {showLLMSelect && (
        <div className="modal-overlay" onClick={() => setShowLLMSelect(false)}>
          <div className="modal-box" onClick={e => e.stopPropagation()}>
            <h3>{tf('selectLLMModel', { current: currentLLM?.name || '-' })}</h3>
            <div className="llm-select-grid">
              {llmConfigs.map(cfg => (
                <div
                  key={cfg.index}
                  className={`llm-select-item ${activeInstance.llm_no === cfg.index ? 'active' : ''}`}
                  onClick={() => { storeSetLLM(activeInstance.id, cfg.index); setShowLLMSelect(false); }}
                >
                  <span className="llm-select-name">{cfg.name}</span>
                  <span className="llm-select-type">{cfg.type}</span>
                </div>
              ))}
            </div>
            <div className="modal-actions">
              <button className="modal-btn cancel" onClick={() => setShowLLMSelect(false)}>{t.close}</button>
            </div>
          </div>
        </div>
      )}

      {/* IM Select Modal */}
      {showIMSelect && (
        <div className="modal-overlay" onClick={() => setShowIMSelect(false)}>
          <div className="modal-box" onClick={e => e.stopPropagation()}>
            <h3>{tf('selectIMChannel', { current: activeInstance?.im_channel || t.imNone })}</h3>
            <div className="im-channel-list">
              {imChannels.map(ch => (
                <div
                  key={ch.id}
                  className={`im-channel-item ${activeInstance?.im_channel === ch.id ? 'active' : ''}`}
                  onClick={() => { setIMChannel(activeInstance!.id, ch.id); setShowIMSelect(false); }}
                >
                  <span className="im-ch-name">{ch.name}</span>
                  {ch.hint && <span className="im-ch-hint">{ch.hint}</span>}
                </div>
              ))}
            </div>
            <p className="im-config-tip">{t.imConfigTip}</p>
            <div className="modal-actions">
              <button className="modal-btn cancel" onClick={() => setShowIMSelect(false)}>{t.close}</button>
            </div>
          </div>
        </div>
      )}

      {/* Session Restore Modal */}
      {showSessionRestore && (
        <div className="modal-overlay" onClick={() => setShowSessionRestore(false)}>
          <div className="modal-box" onClick={e => e.stopPropagation()}>
            <h3>Sessions</h3>
            {sessionsLoading ? (
              <p style={{textAlign:'center'}}>加载中...</p>
            ) : sessions.length === 0 ? (
              <p style={{textAlign:'center', color:'var(--text-dim)'}}>无可用会话日志</p>
            ) : (
              <div className="session-list">
                {sessions.map(s => (
                  <div key={s.name} className="session-item" onClick={() => restoreSession(s.name)}>
                    <span className="session-name">{s.name}</span>
                    <span className="session-meta">{s.modified} · {(s.size / 1024).toFixed(1)}KB</span>
                  </div>
                ))}
              </div>
            )}
            <div className="modal-actions">
              <button className="modal-btn cancel" onClick={() => setShowSessionRestore(false)}>关闭</button>
            </div>
          </div>
        </div>
      )}

      {/* Toast */}
      {toast && <div className="toast-msg">{toast}</div>}
    </div>
  );
}

export default ChatPanel;
