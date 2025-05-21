import {useState} from 'react';
import logo from './assets/images/logo-universal.png';
import './App.css';
import {Greet} from "../wailsjs/go/main/App";

function App() {
    const [resultText, setResultText] = useState("Please enter your name below 👇");
    const [name, setName] = useState('');
    const updateName = (e) => setName(e.target.value);
    const updateResultText = (result) => setResultText(result);

    function greet() {
        Greet(name).then(updateResultText);
    }

    return (
        <div className="flex flex-col items-center justify-center min-h-screen bg-slate-800 text-white">
            <img src={logo} className="w-1/3 mx-auto mb-8" alt="logo"/>
            <div className="text-xl mb-6">{resultText}</div>
            <div className="flex space-x-2">
                <input 
                    className="px-4 py-2 rounded bg-slate-700 text-white border border-slate-600 focus:outline-none focus:ring-2 focus:ring-blue-500"
                    onChange={updateName} 
                    autoComplete="off" 
                    name="input" 
                    type="text"
                    placeholder="Enter your name"
                />
                <button 
                    className="px-4 py-2 bg-blue-500 text-white rounded hover:bg-blue-600 transition-colors"
                    onClick={greet}
                >
                    Greet
                </button>
            </div>
        </div>
    )
}

export default App