const output=document.getElementById('output');
document.getElementById('clear').addEventListener('click',()=>output.textContent='');
document.getElementById('latest').addEventListener('click',()=>output.scrollTop=output.scrollHeight);
